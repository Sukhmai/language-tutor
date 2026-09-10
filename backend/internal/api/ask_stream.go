package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/sukhmai/language-tutor/internal/ask"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/omnara"
)

// askStreamMaxAttempts bounds how many times the relay reopens Omnara's SSE
// stream when it drops before the turn finishes. Omnara's stream sits behind
// Cloudflare and is closed with an HTTP/2 INTERNAL_ERROR once it has replayed
// everything currently available — which, right after an input is queued, can
// be before the model_output exists. Reopening with a higher after_sequence
// picks the (saved) model_output up as soon as it lands.
const askStreamMaxAttempts = 12

// turnOutcome is how one Omnara stream connection ended.
type turnOutcome int

const (
	turnDropped    turnOutcome = iota // upstream closed before end_turn — retry
	turnFinished                      // end_turn seen; "done" already written
	turnErrored                       // Omnara error frame; "error" already written
	turnClientGone                    // request context cancelled — stop, write nothing
)

// newAskStreamHandler serves GET /ask/v1/stream: it relays one Omnara agent's
// SSE event timeline to the caller, re-mapped to a small schema the frontend
// understands (event: message | done | error, each with a JSON body). It sits
// outside the Connect interceptor chain, so it verifies the BFF JWT itself via
// auth.BearerUserID.
//
// bffSecret verifies the 15-minute JWT the BFF mints per request; convSecret
// verifies the conversation token minted by StartConversation.
func newAskStreamHandler(client *omnara.Client, bffSecret, convSecret []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID, err := auth.BearerUserID(r.Header.Get("Authorization"), bffSecret)
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		claims, err := ask.ParseConversationToken(convSecret, r.URL.Query().Get("conversation"))
		if err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if claims.Sub != userID {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		afterSeq, _ := strconv.Atoi(r.URL.Query().Get("after"))

		writeSSEHeaders(w)
		fmt.Fprint(w, ": open\n\n")
		flush(w)

		var sawText bool
		for attempt := 0; attempt < askStreamMaxAttempts; attempt++ {
			if r.Context().Err() != nil {
				return
			}

			body, err := client.StreamEvents(r.Context(), claims.OmnaraAgentID, afterSeq)
			if err != nil {
				if errors.Is(err, omnara.ErrAgentNotFound) {
					writeSSE(w, "error", map[string]any{"message": "conversation expired"})
					flush(w)
					return
				}
				slog.Warn("ask stream: open upstream failed", "attempt", attempt, "err", err)
				if !backoff(r.Context(), attempt) {
					return
				}
				continue
			}

			outcome := relayTurn(r.Context(), w, body, &afterSeq, &sawText)
			body.Close()

			switch outcome {
			case turnFinished, turnErrored, turnClientGone:
				return
			case turnDropped:
				if !backoff(r.Context(), attempt) {
					return
				}
			}
		}

		// Retries exhausted without the turn finishing.
		if sawText {
			writeSSE(w, "done", map[string]any{})
		} else {
			writeSSE(w, "error", map[string]any{"message": "the tutor connection dropped"})
		}
		flush(w)
	}
}

// relayTurn scans one Omnara SSE connection, forwarding events to w until the
// turn finishes, an error frame arrives, the client disconnects, or the
// upstream closes. It advances *afterSeq past every saved event it forwards so
// a reconnect does not replay them, and sets *sawText once any answer text has
// been delivered.
func relayTurn(ctx context.Context, w http.ResponseWriter, body io.Reader, afterSeq *int, sawText *bool) turnOutcome {
	sc := omnara.ScanEvents(body)
	for sc.Scan() {
		if ctx.Err() != nil {
			return turnClientGone
		}

		ev := sc.Event()
		if ev.Sequence > *afterSeq {
			*afterSeq = ev.Sequence
		}

		switch ev.Type {
		case omnara.EventModelOutputDelta:
			if chunk, ok := omnara.TextDelta(ev); ok {
				*sawText = true
				writeSSE(w, "message", map[string]any{
					"role": "tutor", "text": chunk, "replace": false, "done": false, "seq": ev.Sequence,
				})
			}
		case omnara.EventModelOutput:
			if full, ok := omnara.FinalText(ev); ok {
				*sawText = true
				writeSSE(w, "message", map[string]any{
					"role": "tutor", "text": full, "replace": true, "done": false, "seq": ev.Sequence,
				})
			}
			// A "tool_use" stop is an interim turn (e.g. web_search); the
			// answer continues in a later model_output. Only "end_turn" (or an
			// absent reason) finishes the learner's turn.
			if reason := omnara.StopReason(ev); reason == "" || reason == "end_turn" {
				writeSSE(w, "done", map[string]any{"seq": ev.Sequence})
				flush(w)
				return turnFinished
			}
		case omnara.EventError:
			writeSSE(w, "error", map[string]any{"message": omnara.ErrorMessage(ev)})
			flush(w)
			return turnErrored
		default:
			// agent_input, tool_result, tool_call_update, context_checkpoint —
			// not surfaced in the MVP. *afterSeq was still advanced above.
			continue
		}
		flush(w)
	}

	if ctx.Err() != nil {
		return turnClientGone
	}
	if err := sc.Err(); err != nil {
		slog.Warn("ask stream: upstream read error", "err", err)
	}
	return turnDropped
}

// backoff sleeps between reconnect attempts, capped at 1s, and reports whether
// the caller should keep going (false = context cancelled).
func backoff(ctx context.Context, attempt int) bool {
	d := time.Duration(attempt+1) * 250 * time.Millisecond
	if d > time.Second {
		d = time.Second
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func writeSSEHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no") // disable proxy buffering (nginx)
	w.WriteHeader(http.StatusOK)
}

func writeSSE(w http.ResponseWriter, event string, data any) {
	payload, err := json.Marshal(data)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, payload)
}

func flush(w http.ResponseWriter) {
	_ = http.NewResponseController(w).Flush()
}
