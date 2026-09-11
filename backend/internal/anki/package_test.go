package anki

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

func TestCleanField(t *testing.T) {
	got := CleanField(`<b>{{c1::hablar::verb}}</b><br>to speak &amp; talk`)
	if got != "hablar, to speak & talk" {
		t.Fatalf("CleanField() = %q", got)
	}
}

func TestExportCanBeParsed(t *testing.T) {
	now := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
	data, err := Export([]ExportWord{{
		ID: "a6c8a9c0-294e-4a4b-a786-d3ee70f53626", Lemma: "hablar",
		Translation: "to speak", POS: "VERB", Language: "es", Phase: "active",
		Due: now.AddDate(0, 0, 5), LastReview: now.AddDate(0, 0, -2), State: 2,
		Stability: 12.5, Difficulty: 4.2, Reps: 7, Lapses: 1, ScheduledDays: 7,
	}}, "Language Tutor - ES", now)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.Notes) != 1 || len(pkg.Notes[0].Cards) != 1 {
		t.Fatalf("unexpected package: %+v", pkg)
	}
	note, card := pkg.Notes[0], pkg.Notes[0].Cards[0]
	if note.Fields[1] != "hablar" || note.Fields[2] != "to speak" {
		t.Fatalf("unexpected fields: %#v", note.Fields)
	}
	if card.Stability != 12.5 || card.Difficulty != 4.2 || card.Reps != 7 {
		t.Fatalf("unexpected schedule: %+v", card)
	}
	if !card.DueAt.Equal(now.AddDate(0, 0, 5)) {
		t.Fatalf("due date = %v", card.DueAt)
	}
}

func TestParsesModernNormalizedPackage(t *testing.T) {
	now := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
	path := t.TempDir() + "/collection.anki2"
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if err = createSchema(db, "Spanish", now); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE fields (ntid integer,ord integer,name text,config blob,PRIMARY KEY(ntid,ord)); CREATE TABLE templates (ntid integer,ord integer,name text,mtime_secs integer,usn integer,config blob,PRIMARY KEY(ntid,ord)); CREATE TABLE notetypes (id integer PRIMARY KEY,name text,mtime_secs integer,usn integer,config blob); CREATE TABLE decks (id integer PRIMARY KEY,name text,mtime_secs integer,usn integer,common blob,kind blob); INSERT INTO notetypes VALUES (1607392319,'Vocabulary',0,0,''); INSERT INTO fields VALUES (1607392319,0,'Word',''),(1607392319,1,'Translation',''); INSERT INTO templates VALUES (1607392319,0,'Forward',0,0,''); INSERT INTO decks VALUES (1607392320,'Spanish'||char(31)||'Core',0,0,'',''); UPDATE col SET ver=15,models='',decks=''`)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err = insertExportWord(tx, ExportWord{ID: "word-1", Lemma: "hablar", Translation: "to speak", POS: "VERB", Language: "es"}, now); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	encoder, err := zstd.NewWriter(&compressed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = encoder.Write(raw); err != nil {
		t.Fatal(err)
	}
	encoder.Close()
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	zf, err := zw.Create("collection.anki21b")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = zf.Write(compressed.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	pkg, err := Parse(archive.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(pkg.NoteTypes) != 1 || pkg.NoteTypes[0].Fields[0].Name != "Word" || pkg.Decks[0].Name != "Spanish::Core" {
		t.Fatalf("unexpected modern metadata: %+v %+v", pkg.NoteTypes, pkg.Decks)
	}
}

func TestRejectsOversizedPackageBeforeParsing(t *testing.T) {
	_, err := Parse(bytes.Repeat([]byte{'x'}, MaxPackageBytes+1))
	if err == nil {
		t.Fatal("expected size error")
	}
}
