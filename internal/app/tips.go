package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"motdy/internal/config"
	"motdy/internal/tips"
)

// knownTipsPath is where the tips this config's user has learned are kept,
// next to the saved results.
func (o *Options) knownTipsPath() (string, error) {
	path, err := o.snapshotPath()
	if err != nil {
		return "", err
	}
	hash := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(path), "snapshot-"), ".json")
	return filepath.Join(filepath.Dir(path), "tips-"+hash+".known"), nil
}

func (o *Options) tipStore() (tips.Store, error) {
	path, err := o.knownTipsPath()
	return tips.Store{Path: path}, err
}

// todaysTip is the tip to show, or nil. A store that cannot be read only
// costs the "learned" marks, never the MOTD.
func (o *Options) todaysTip(cfg *config.Config) *config.Tip {
	if len(cfg.Tips) == 0 {
		return nil
	}
	var known map[string]bool
	store, err := o.tipStore()
	if err == nil {
		known, err = store.Load()
	}
	if err != nil {
		o.warnf("could not read the learned tips: %v", err)
	}
	return tips.Pick(cfg.Tips, known, o.Now())
}

func (o *Options) loadForTips() (*config.Config, error) {
	o.withDefaults()
	return config.Load(o.ConfigPath)
}

const noTips = "No tips yet. Add one with: motdy tip add \"what to remember\" \"command\"\n"

// Tip prints today's tip.
func Tip(o Options) error {
	cfg, err := o.loadForTips()
	if err != nil {
		return err
	}
	tip := o.todaysTip(cfg)
	switch {
	case len(cfg.Tips) == 0:
		_, err = fmt.Fprint(o.Stdout, noTips)
	case tip == nil:
		_, err = fmt.Fprintln(o.Stdout, "You know all your tips. Add more with: motdy tip add")
	case tip.Command == "":
		_, err = fmt.Fprintln(o.Stdout, tip.Text)
	default:
		_, err = fmt.Fprintf(o.Stdout, "%s\n  %s\n", tip.Text, tip.Command)
	}
	return err
}

// TipList prints every tip with its id and whether it is learned.
func TipList(o Options) error {
	cfg, err := o.loadForTips()
	if err != nil {
		return err
	}
	if len(cfg.Tips) == 0 {
		_, err = fmt.Fprint(o.Stdout, noTips)
		return err
	}
	var known map[string]bool
	if store, err := o.tipStore(); err == nil {
		known, _ = store.Load()
	}
	for _, tip := range cfg.Tips {
		state := ""
		if known[tips.ID(tip)] {
			state = "  (learned)"
		}
		if _, err := fmt.Fprintf(o.Stdout, "%s  %s%s\n", tips.ID(tip), tips.Line(&tip), state); err != nil {
			return err
		}
	}
	return nil
}

// TipKnown retires a tip, so it is not shown again: the one with this id, or
// today's when id is empty.
func TipKnown(o Options, id string) error {
	cfg, err := o.loadForTips()
	if err != nil {
		return err
	}
	var tip *config.Tip
	if id == "" {
		if tip = o.todaysTip(cfg); tip == nil {
			return fmt.Errorf("no tip to retire: there is none showing")
		}
	} else {
		for _, candidate := range cfg.Tips {
			if tips.ID(candidate) == id {
				tip = &candidate
			}
		}
		if tip == nil {
			return fmt.Errorf("no tip with id %q (see motdy tip list)", id)
		}
	}
	store, err := o.tipStore()
	if err != nil {
		return err
	}
	if err := store.Retire(tips.ID(*tip)); err != nil {
		return fmt.Errorf("retire tip: %w", err)
	}
	_, err = fmt.Fprintf(o.Stdout, "Retired: %s\n", tip.Text)
	return err
}

// TipAdd appends a tip to the config.
func TipAdd(o Options, text, command string) error {
	o.withDefaults()
	if err := tips.Add(o.ConfigPath, config.Tip{Text: text, Command: command}); err != nil {
		return err
	}
	_, err := fmt.Fprintf(o.Stdout, "Added: %s\n", text)
	return err
}
