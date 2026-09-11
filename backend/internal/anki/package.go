// Package anki implements the small, vocabulary-shaped subset of Anki deck
// packages that Language Tutor can honestly preserve. It deliberately does
// not attempt to render templates or extract media.
package anki

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
	_ "modernc.org/sqlite"
)

const (
	MaxPackageBytes    = 25 << 20
	MaxCollectionBytes = 100 << 20
	MaxNotes           = 50_000
)

var (
	errTooLarge = errors.New("anki package exceeds the supported size")
	tagRE       = regexp.MustCompile(`(?s)<[^>]*>`)
	clozeRE     = regexp.MustCompile(`\{\{c\d+::(.*?)(?:::[^}]*)?\}\}`)
)

type Field struct {
	Index int
	Name  string
}

type Template struct {
	Ordinal int
	Name    string
}

type NoteType struct {
	ID        string
	Name      string
	Fields    []Field
	Templates []Template
	NoteCount int
}

type Deck struct {
	ID        string
	Name      string
	CardCount int
}

type Package struct {
	Version   string
	CreatedAt time.Time
	NoteTypes []NoteType
	Decks     []Deck
	Notes     []Note
}

type Note struct {
	ID     int64
	GUID   string
	TypeID string
	Fields []string
	Cards  []Card
}

type Card struct {
	ID             int64
	DeckID         string
	Ordinal        int
	Type           int
	Queue          int
	Due            int64
	Interval       int32
	Reps           int32
	Lapses         int32
	Stability      float64
	Difficulty     float64
	DesiredRetain  float64
	Decay          float64
	LastReviewedAt time.Time
	DueAt          time.Time
}

func CleanField(s string) string {
	s = clozeRE.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, "<br>", ", ")
	s = strings.ReplaceAll(s, "<br/>", ", ")
	s = strings.ReplaceAll(s, "<br />", ", ")
	s = tagRE.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = strings.Join(strings.Fields(s), " ")
	return strings.ReplaceAll(s, " ,", ",")
}

func Parse(data []byte) (*Package, error) {
	if len(data) == 0 {
		return nil, errors.New("empty Anki package")
	}
	if len(data) > MaxPackageBytes {
		return nil, errTooLarge
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("open Anki package: %w", err)
	}
	var collection *zip.File
	version := ""
	for _, name := range []string{"collection.anki21b", "collection.anki21", "collection.anki2"} {
		for _, f := range zr.File {
			if f.Name == name {
				collection = f
				version = map[string]string{"collection.anki21b": "modern", "collection.anki21": "legacy-2", "collection.anki2": "legacy-1"}[name]
				break
			}
		}
		if collection != nil {
			break
		}
	}
	if collection == nil {
		return nil, errors.New("package has no supported Anki collection")
	}
	if collection.UncompressedSize64 > MaxCollectionBytes {
		return nil, errTooLarge
	}
	r, err := collection.Open()
	if err != nil {
		return nil, fmt.Errorf("open collection: %w", err)
	}
	defer r.Close()
	var source io.Reader = io.LimitReader(r, MaxCollectionBytes+1)
	var decoder *zstd.Decoder
	if collection.Name == "collection.anki21b" {
		decoder, err = zstd.NewReader(source, zstd.WithDecoderMaxMemory(MaxCollectionBytes))
		if err != nil {
			return nil, fmt.Errorf("decompress collection: %w", err)
		}
		defer decoder.Close()
		source = io.LimitReader(decoder, MaxCollectionBytes+1)
	}
	dbBytes, err := io.ReadAll(source)
	if err != nil {
		return nil, fmt.Errorf("read collection: %w", err)
	}
	if len(dbBytes) > MaxCollectionBytes {
		return nil, errTooLarge
	}
	path, cleanup, err := tempSQLite(dbBytes)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&immutable=1")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	return readCollection(db, version)
}

func tempSQLite(data []byte) (string, func(), error) {
	f, err := os.CreateTemp("", "language-tutor-anki-*.anki2")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	if _, err := f.Write(data); err != nil {
		f.Close()
		cleanup()
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	return f.Name(), cleanup, nil
}

type rawModel struct {
	Name string `json:"name"`
	Flds []struct {
		Name string `json:"name"`
		Ord  int    `json:"ord"`
	} `json:"flds"`
	Tmpls []struct {
		Name string `json:"name"`
		Ord  int    `json:"ord"`
	} `json:"tmpls"`
}

type rawDeck struct {
	Name string `json:"name"`
}

func readCollection(db *sql.DB, version string) (*Package, error) {
	var modelsJSON, decksJSON string
	var created int64
	var schemaVersion int
	if err := db.QueryRow(`SELECT models, decks, crt, ver FROM col LIMIT 1`).Scan(&modelsJSON, &decksJSON, &created, &schemaVersion); err != nil {
		return nil, fmt.Errorf("read Anki metadata: %w", err)
	}
	p := &Package{Version: version, CreatedAt: time.Unix(created, 0)}
	var err error
	if schemaVersion >= 15 {
		err = readNormalizedMetadata(db, p)
	} else {
		err = readLegacyMetadata(modelsJSON, decksJSON, p)
	}
	if err != nil {
		return nil, err
	}
	return readNotesAndCards(db, p)
}

func readLegacyMetadata(modelsJSON, decksJSON string, p *Package) error {
	var models map[string]rawModel
	var decks map[string]rawDeck
	if json.Unmarshal([]byte(modelsJSON), &models) != nil || json.Unmarshal([]byte(decksJSON), &decks) != nil {
		return errors.New("invalid Anki metadata")
	}
	for id, model := range models {
		nt := NoteType{ID: id, Name: model.Name}
		for _, f := range model.Flds {
			nt.Fields = append(nt.Fields, Field{Index: f.Ord, Name: f.Name})
		}
		for _, t := range model.Tmpls {
			nt.Templates = append(nt.Templates, Template{Ordinal: t.Ord, Name: t.Name})
		}
		sort.Slice(nt.Fields, func(i, j int) bool { return nt.Fields[i].Index < nt.Fields[j].Index })
		sort.Slice(nt.Templates, func(i, j int) bool { return nt.Templates[i].Ordinal < nt.Templates[j].Ordinal })
		p.NoteTypes = append(p.NoteTypes, nt)
	}
	for id, deck := range decks {
		p.Decks = append(p.Decks, Deck{ID: id, Name: deck.Name})
	}
	return nil
}

func readNormalizedMetadata(db *sql.DB, p *Package) error {
	rows, err := db.Query(`SELECT id,name FROM notetypes`)
	if err != nil {
		return fmt.Errorf("read Anki note types: %w", err)
	}
	for rows.Next() {
		var id int64
		var nt NoteType
		if err := rows.Scan(&id, &nt.Name); err != nil {
			rows.Close()
			return err
		}
		nt.ID = strconv.FormatInt(id, 10)
		fieldRows, err := db.Query(`SELECT ord,name FROM fields WHERE ntid=? ORDER BY ord`, id)
		if err != nil {
			rows.Close()
			return err
		}
		for fieldRows.Next() {
			var field Field
			if err := fieldRows.Scan(&field.Index, &field.Name); err != nil {
				fieldRows.Close()
				rows.Close()
				return err
			}
			nt.Fields = append(nt.Fields, field)
		}
		fieldRows.Close()
		templateRows, err := db.Query(`SELECT ord,name FROM templates WHERE ntid=? ORDER BY ord`, id)
		if err != nil {
			rows.Close()
			return err
		}
		for templateRows.Next() {
			var template Template
			if err := templateRows.Scan(&template.Ordinal, &template.Name); err != nil {
				templateRows.Close()
				rows.Close()
				return err
			}
			nt.Templates = append(nt.Templates, template)
		}
		templateRows.Close()
		p.NoteTypes = append(p.NoteTypes, nt)
	}
	rows.Close()
	deckRows, err := db.Query(`SELECT id,name FROM decks`)
	if err != nil {
		return fmt.Errorf("read Anki decks: %w", err)
	}
	defer deckRows.Close()
	for deckRows.Next() {
		var id int64
		var name string
		if err := deckRows.Scan(&id, &name); err != nil {
			return err
		}
		p.Decks = append(p.Decks, Deck{ID: strconv.FormatInt(id, 10), Name: strings.ReplaceAll(name, "\x1f", "::")})
	}
	return nil
}

func readNotesAndCards(db *sql.DB, p *Package) (*Package, error) {
	modelIndex := map[string]int{}
	for i := range p.NoteTypes {
		modelIndex[p.NoteTypes[i].ID] = i
	}
	deckIndex := map[string]int{}
	for i := range p.Decks {
		deckIndex[p.Decks[i].ID] = i
	}
	rows, err := db.Query(`SELECT id, guid, mid, flds FROM notes ORDER BY id LIMIT ?`, MaxNotes+1)
	if err != nil {
		return nil, fmt.Errorf("read Anki notes: %w", err)
	}
	defer rows.Close()
	noteByID := map[int64]*Note{}
	for rows.Next() {
		var n Note
		var mid int64
		var fields string
		if err := rows.Scan(&n.ID, &n.GUID, &mid, &fields); err != nil {
			return nil, err
		}
		if len(p.Notes) >= MaxNotes {
			return nil, errTooLarge
		}
		n.TypeID = strconv.FormatInt(mid, 10)
		n.Fields = strings.Split(fields, "\x1f")
		p.Notes = append(p.Notes, n)
		noteByID[n.ID] = &p.Notes[len(p.Notes)-1]
		if i, ok := modelIndex[n.TypeID]; ok {
			p.NoteTypes[i].NoteCount++
		}
	}
	cards, err := db.Query(`SELECT c.id,c.nid,c.did,c.ord,c.type,c.queue,c.due,c.ivl,c.reps,c.lapses,c.data,COALESCE(MAX(r.id),0) FROM cards c LEFT JOIN revlog r ON r.cid=c.id GROUP BY c.id`)
	if err != nil {
		return nil, fmt.Errorf("read Anki cards: %w", err)
	}
	defer cards.Close()
	for cards.Next() {
		var c Card
		var nid, did, lastRevlog int64
		var data string
		if err := cards.Scan(&c.ID, &nid, &did, &c.Ordinal, &c.Type, &c.Queue, &c.Due, &c.Interval, &c.Reps, &c.Lapses, &data, &lastRevlog); err != nil {
			return nil, err
		}
		c.DeckID = strconv.FormatInt(did, 10)
		parseCardData(data, &c)
		if (c.Type == 1 || c.Type == 3) && c.Due > 1_000_000_000 {
			c.DueAt = time.Unix(c.Due, 0)
		} else if c.Type == 2 {
			c.DueAt = p.CreatedAt.AddDate(0, 0, int(c.Due))
		}
		if c.LastReviewedAt.IsZero() && lastRevlog > 0 {
			c.LastReviewedAt = time.UnixMilli(lastRevlog)
		}
		if n := noteByID[nid]; n != nil {
			n.Cards = append(n.Cards, c)
		}
		if i, ok := deckIndex[c.DeckID]; ok {
			p.Decks[i].CardCount++
		}
	}
	sort.Slice(p.NoteTypes, func(i, j int) bool { return p.NoteTypes[i].Name < p.NoteTypes[j].Name })
	sort.Slice(p.Decks, func(i, j int) bool { return p.Decks[i].Name < p.Decks[j].Name })
	return p, nil
}

func parseCardData(raw string, c *Card) {
	var v map[string]any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return
	}
	c.Stability = number(v["s"])
	c.Difficulty = number(v["d"])
	c.DesiredRetain = number(v["dr"])
	c.Decay = number(v["decay"])
	if c.Decay == 0 {
		c.Decay = number(v["dc"])
		if c.Decay == 0 {
			c.Decay = -0.5
		}
	}
	seconds := int64(number(v["lrt"]))
	if seconds == 0 {
		seconds = int64(number(v["ld"]))
	}
	if seconds > 0 {
		c.LastReviewedAt = time.Unix(seconds, 0)
	}
}

func number(v any) float64 {
	if n, ok := v.(float64); ok {
		return n
	}
	return 0
}

type ExportWord struct {
	ID, Lemma, Translation, POS, Language string
	Phase                                 string
	Due, LastReview                       time.Time
	State                                 int16
	Stability, Difficulty                 float64
	Reps, Lapses, ScheduledDays           int32
}

func Export(words []ExportWord, deckName string, now time.Time) ([]byte, error) {
	f, err := os.CreateTemp("", "language-tutor-export-*.anki2")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	f.Close()
	defer os.Remove(path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if err := createSchema(db, deckName, now); err != nil {
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	for _, w := range words {
		if err := insertExportWord(tx, w, now); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if err := db.Close(); err != nil {
		return nil, err
	}
	collection, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	zf, _ := zw.Create("collection.anki21")
	if _, err := zf.Write(collection); err != nil {
		return nil, err
	}
	mf, _ := zw.Create("media")
	_, _ = mf.Write([]byte("{}"))
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func stableInt(s string) int64 {
	h := sha256.Sum256([]byte(s))
	return int64(binary.BigEndian.Uint64(h[:8]) & 0x7fffffffffffffff)
}

func createSchema(db *sql.DB, deckName string, now time.Time) error {
	modelID, deckID := int64(1607392319), int64(1607392320)
	model := map[string]any{"id": modelID, "name": "Language Tutor Vocabulary", "type": 0, "mod": now.Unix(), "usn": -1, "sortf": 1, "did": deckID, "css": ".card { font-family: serif; font-size: 24px; text-align: center; }", "flds": []map[string]any{{"name": "LanguageTutorID", "ord": 0}, {"name": "Word", "ord": 1}, {"name": "Translation", "ord": 2}, {"name": "POS", "ord": 3}, {"name": "Language", "ord": 4}}, "tmpls": []map[string]any{{"name": "Word → meaning", "ord": 0, "qfmt": "{{Word}}", "afmt": "{{FrontSide}}<hr id=answer>{{Translation}}"}}}
	deck := map[string]any{"id": deckID, "name": deckName, "mod": now.Unix(), "usn": -1, "desc": "", "dyn": 0, "conf": 1}
	dconf := map[string]any{"1": map[string]any{"id": 1, "name": "Default", "mod": now.Unix(), "usn": -1}}
	models, _ := json.Marshal(map[string]any{strconv.FormatInt(modelID, 10): model})
	decks, _ := json.Marshal(map[string]any{strconv.FormatInt(deckID, 10): deck})
	dc, _ := json.Marshal(dconf)
	schema := `CREATE TABLE col (id integer primary key, crt integer not null, mod integer not null, scm integer not null, ver integer not null, dty integer not null, usn integer not null, ls integer not null, conf text not null, models text not null, decks text not null, dconf text not null, tags text not null); CREATE TABLE notes (id integer primary key, guid text not null, mid integer not null, mod integer not null, usn integer not null, tags text not null, flds text not null, sfld integer not null, csum integer not null, flags integer not null, data text not null); CREATE TABLE cards (id integer primary key, nid integer not null, did integer not null, ord integer not null, mod integer not null, usn integer not null, type integer not null, queue integer not null, due integer not null, ivl integer not null, factor integer not null, reps integer not null, lapses integer not null, left integer not null, odue integer not null, odid integer not null, flags integer not null, data text not null); CREATE TABLE revlog (id integer primary key, cid integer not null, usn integer not null, ease integer not null, ivl integer not null, lastIvl integer not null, factor integer not null, time integer not null, type integer not null); CREATE TABLE graves (usn integer not null, oid integer not null, type integer not null);`
	if _, err := db.Exec(schema); err != nil {
		return err
	}
	_, err := db.Exec(`INSERT INTO col VALUES (1,?,?,?,?,0,-1,0,'{}',?,?,?,'{}')`, now.Unix(), now.UnixMilli(), now.UnixMilli(), 11, string(models), string(decks), string(dc))
	return err
}

func insertExportWord(tx *sql.Tx, w ExportWord, now time.Time) error {
	nid, cid := stableInt("note:"+w.ID), stableInt("card:"+w.ID)
	h := sha256.Sum256([]byte(w.ID))
	guid := hex.EncodeToString(h[:6])
	flds := strings.Join([]string{w.ID, w.Lemma, w.Translation, w.POS, w.Language}, "\x1f")
	_, err := tx.Exec(`INSERT INTO notes VALUES (?,?,?,?, -1,'',?,?,0,0,'')`, nid, guid, 1607392319, now.Unix(), flds, w.Lemma)
	if err != nil {
		return err
	}
	typev, queue, due := 0, 0, int64(len(w.ID))
	data := ""
	if w.Phase == "active" && w.Stability > 0 && w.Difficulty > 0 {
		typev = 2
		queue = 2
		due = int64(w.Due.Sub(time.Unix(now.Unix(), 0)) / (24 * time.Hour))
		if due < 0 {
			due = 0
		}
		b, _ := json.Marshal(map[string]any{"s": w.Stability, "d": w.Difficulty, "dr": 0.9, "lrt": w.LastReview.Unix()})
		data = string(b)
	}
	_, err = tx.Exec(`INSERT INTO cards VALUES (?,?,?,?,?,-1,?,?,?,?,2500,?,?,0,0,0,0,?)`, cid, nid, 1607392320, 0, now.Unix(), typev, queue, due, w.ScheduledDays, w.Reps, w.Lapses, data)
	return err
}

// Selected returns notes/cards included by a deck and note mapping.
func (p *Package) Selected(deckIDs map[string]bool, noteTypeID string, cardOrdinal int) []struct {
	Note Note
	Card *Card
} {
	var out []struct {
		Note Note
		Card *Card
	}
	for _, n := range p.Notes {
		if n.TypeID != noteTypeID {
			continue
		}
		var picked *Card
		for i := range n.Cards {
			if n.Cards[i].Ordinal == cardOrdinal && (len(deckIDs) == 0 || deckIDs[n.Cards[i].DeckID]) {
				c := n.Cards[i]
				picked = &c
				break
			}
		}
		if picked != nil {
			out = append(out, struct {
				Note Note
				Card *Card
			}{n, picked})
		}
	}
	return out
}
