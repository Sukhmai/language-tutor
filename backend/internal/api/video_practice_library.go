package api

import (
	"context"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/sukhmai/language-tutor/internal/auth"
	"github.com/sukhmai/language-tutor/internal/db"
	practicev1 "github.com/sukhmai/language-tutor/internal/gen/practice/v1"
	"github.com/sukhmai/language-tutor/internal/videopractice"
	"golang.org/x/sync/errgroup"
)

const (
	// The hub shows a shelf, not an archive: the most recent videos only.
	maxLibraryVideos = 50
	// Per-video set loads run a few at a time so a large library doesn't hold
	// many pool connections at once.
	libraryLoadConcurrency = 4
)

// ListVideos backs the practice hub's video library. Each video carries its
// frozen excerpt plan and its sets so the BFF can derive per-excerpt states
// with the same merge the thread page uses (buildExcerptEntries). Unlike
// SuggestExcerpts it records no "offer viewed" event: listing the shelf isn't
// an offer on any one video.
func (h *VideoPracticeHandler) ListVideos(ctx context.Context, req *connect.Request[practicev1.ListVideosRequest]) (*connect.Response[practicev1.ListVideosResponse], error) {
	user, err := auth.RequiredUserID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := h.pool.Query(ctx, `SELECT t.id,t.id::text,t.thread_id::text,COALESCE(NULLIF(th.title,''),''),COALESCE(t.url,''),t.excerpts_planned_at IS NOT NULL,t.created_at,
  COALESCE((SELECT MAX(tm.end_millis) FROM text_audio_tracks tr JOIN text_token_audio_timings tm ON tm.track_id=tr.id WHERE tr.text_id=t.id),0),
  (SELECT MAX(COALESCE(s.completed_at,s.created_at)) FROM video_practice_sets s WHERE s.text_id=t.id AND s.user_id=$1 AND s.status<>'abandoned') AS last_practiced
FROM texts t JOIN threads th ON th.id=t.thread_id
WHERE t.user_id=$1 AND t.source='youtube' AND ($2='' OR t.language=$2)
ORDER BY last_practiced DESC NULLS LAST,t.created_at DESC,t.id DESC
LIMIT $3`, user, req.Msg.Language, maxLibraryVideos)
	if err != nil {
		return nil, practiceErr(err)
	}
	type libraryRow struct {
		id      pgtype.UUID
		planned bool
		video   *practicev1.LibraryVideo
	}
	var list []libraryRow
	for rows.Next() {
		r := libraryRow{video: &practicev1.LibraryVideo{}}
		var created, lastPracticed pgtype.Timestamptz
		if err = rows.Scan(&r.id, &r.video.TextId, &r.video.ThreadId, &r.video.Title, &r.video.Url, &r.planned, &created, &r.video.DurationMillis, &lastPracticed); err != nil {
			rows.Close()
			return nil, practiceErr(err)
		}
		r.video.CreatedAt = formatUTC(created)
		list = append(list, r)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, practiceErr(err)
	}

	// One query for every planned video's excerpts, not a candidate scan each.
	var plannedIDs []pgtype.UUID
	for _, r := range list {
		if r.planned {
			plannedIDs = append(plannedIDs, r.id)
		}
	}
	planned := map[pgtype.UUID][]*db.VideoExcerpt{}
	if len(plannedIDs) > 0 {
		excerpts, err := db.New(h.pool).ListVideoExcerptsForTexts(ctx, plannedIDs)
		if err != nil {
			return nil, practiceErr(err)
		}
		for _, e := range excerpts {
			planned[e.TextID] = append(planned[e.TextID], e)
		}
	}

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(libraryLoadConcurrency)
	for _, r := range list {
		g.Go(func() error {
			sets, _, err := h.loadSetSummaries(gctx, user, setFilter{textID: r.video.TextId, limit: maxSetListLimit})
			if err != nil {
				return err
			}
			for _, s := range sets {
				if s.Status != "abandoned" {
					r.video.Sets = append(r.video.Sets, s)
				}
			}
			for _, c := range videopractice.FromRows(planned[r.id]) {
				r.video.Suggestions = append(r.video.Suggestions, excerptProto(c))
			}
			// Not yet planned reads as still processing: nothing to practise
			// until the pipeline's last stage has written the excerpt plan.
			r.video.Processing = !r.planned && len(r.video.Sets) == 0
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, practiceErr(err)
	}

	out := &practicev1.ListVideosResponse{Videos: make([]*practicev1.LibraryVideo, 0, len(list))}
	for _, r := range list {
		out.Videos = append(out.Videos, r.video)
	}
	return connect.NewResponse(out), nil
}
