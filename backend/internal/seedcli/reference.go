package seedcli

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

type Kind string

const (
	LemmaFrequency   Kind = "lemma_freq"
	LexemeFrequency  Kind = "lexeme_freq"
	LemmaSenses      Kind = "lemma_senses"
	ProbeLexemes     Kind = "probe_lexemes"
	LemmaPseudowords Kind = "lemma_pseudowords"
)

type ReferenceOptions struct {
	Language       string
	TargetLanguage string
	CSVPath        string
}

var languageCode = regexp.MustCompile(`^[a-z]{2,3}$`)

// ParseReference gives every reference-data loader the same language and
// artifact convention. Spanish defaults preserve the existing manual seeding
// commands; other languages must be selected explicitly.
func ParseReference(args []string, kind Kind) (ReferenceOptions, error) {
	var opts ReferenceOptions
	flags := flag.NewFlagSet(string(kind), flag.ContinueOnError)
	flags.StringVar(&opts.Language, "language", "es", "source language code")
	if kind == LemmaSenses {
		flags.StringVar(&opts.TargetLanguage, "target-language", "en", "translation language code")
	}
	flags.StringVar(&opts.CSVPath, "file", "", "CSV artifact path")
	if err := flags.Parse(args); err != nil {
		return opts, err
	}
	if flags.NArg() == 1 && opts.CSVPath == "" {
		// Preserve the loaders' original optional positional CSV path.
		opts.CSVPath = flags.Arg(0)
	} else if flags.NArg() > 0 {
		return opts, errors.New("unexpected positional argument; use -file for the CSV path")
	}
	if !languageCode.MatchString(opts.Language) {
		return opts, fmt.Errorf("invalid source language %q", opts.Language)
	}
	if kind == LemmaSenses && !languageCode.MatchString(opts.TargetLanguage) {
		return opts, fmt.Errorf("invalid target language %q", opts.TargetLanguage)
	}
	prefix := opts.Language + "_"
	if kind == LemmaSenses && (opts.Language != "es" || opts.TargetLanguage != "en") {
		prefix = opts.Language + "_" + opts.TargetLanguage + "_"
	}
	if opts.CSVPath == "" {
		opts.CSVPath = filepath.Join("..", "data", prefix+string(kind)+".csv")
	} else if !strings.HasPrefix(filepath.Base(opts.CSVPath), prefix) {
		return opts, fmt.Errorf("artifact filename must start with %q to avoid loading another language pair's data", prefix)
	}
	return opts, nil
}
