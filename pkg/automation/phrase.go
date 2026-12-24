package automation

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	lua "github.com/yuin/gopher-lua"
	"github.com/yuin/gopher-lua/ast"
	"golang.org/x/text/unicode/norm"
)

// Phrases: phrase({"..."}, fn) waits for words someone says to the app. They are read from the
// code before it runs, as devices are, so one that is not loaded (paused) has them too.

const (
	fnPhrase       = "phrase"
	maxPhrases     = 10 // per automation, over all its phrase() calls
	minPhraseRunes = 3  // after normalizing, as maxPhraseRunes
	maxPhraseRunes = 80
	maxPhraseBytes = 400 // as written
)

const phraseUsage = `phrase() takes a list of phrases in quotes and a function: phrase({"good night"}, fn)`

// phraseTrigger is one phrase() call.
type phraseTrigger struct {
	texts []string // as the author wrote them
	fn    *lua.LFunction
}

// normalizePhrase is what two phrases are compared by: NFC, lower case, punctuation as spaces,
// single spaces. Diacritics stay.
func normalizePhrase(s string) string {
	s = norm.NFC.String(strings.ToLower(s))
	s = strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// phrase reads the phrases of a phrase() call; what is wrong with it is kept apart, for the
// code may have a function of its own by that name.
func (r *rewriter) phrase(e *ast.FuncCallExpr) {
	fail := func(format string, args ...any) {
		if r.phraseErr == nil {
			r.phraseErr = &CheckError{Line: e.Line(), Msg: fmt.Sprintf(format, args...)}
		}
	}
	if r.funcs > 0 {
		fail("phrase() belongs at the top of the automation, not inside a callback")
		return
	}
	var list *ast.TableExpr
	if len(e.Args) == 2 {
		list, _ = e.Args[0].(*ast.TableExpr)
	}
	if list == nil || len(list.Fields) == 0 {
		fail(phraseUsage)
		return
	}
	for _, f := range list.Fields {
		s, ok := f.Value.(*ast.StringExpr)
		if !ok || f.Key != nil {
			fail(phraseUsage)
			return
		}
		if n := utf8.RuneCountInString(normalizePhrase(s.Value)); n < minPhraseRunes || n > maxPhraseRunes || len(s.Value) > maxPhraseBytes {
			fail("a phrase has %d to %d characters, not counting punctuation", minPhraseRunes, maxPhraseRunes)
			return
		}
		r.phrases = append(r.phrases, s.Value)
	}
	if len(r.phrases) > maxPhrases {
		fail("an automation may wait for at most %d phrases", maxPhrases)
	}
}

// Phrases lists the phrases code waits for, as the author wrote them; none when it does not compile.
func Phrases(code string) []string {
	if !strings.Contains(code, fnPhrase) {
		return nil
	}
	_, d, err := compile(code, "automation")
	if err != nil {
		return nil
	}
	return d.phrases
}

func (a *automation) registerPhrase() {
	a.sb.set(fnPhrase, func(L *lua.LState) int {
		a.needTrigger(L, fnPhrase)
		list, fn := L.CheckTable(1), L.CheckFunction(2)
		p := phraseTrigger{fn: fn}
		for i := 1; i <= list.Len(); i++ {
			s, ok := list.RawGetInt(i).(lua.LString)
			if !ok || !slices.Contains(a.declared, string(s)) { // called by another name
				L.RaiseError(phraseUsage)
			}
			for _, other := range a.phrases {
				if other.waitsFor(normalizePhrase(string(s))) != "" {
					L.RaiseError("two phrase() wait for %q", string(s))
				}
			}
			p.texts = append(p.texts, string(s))
		}
		a.phrases = append(a.phrases, p)
		return 0
	})
}

// waitsFor is the text of p that is said (normalized), "" for none.
func (p phraseTrigger) waitsFor(said string) string {
	for _, t := range p.texts {
		if normalizePhrase(t) == said {
			return t
		}
	}
	return ""
}

// --- One phrase, one automation ---

// PhraseTakenError refuses a phrase an enabled automation already waits for. Its text does not
// name that automation; Named does, for someone who may see it.
type PhraseTakenError struct {
	Phrase string
	By     Summary // the automation that has it: ID, Text, Author and Devices
}

func (e *PhraseTakenError) Error() string {
	return fmt.Sprintf("another automation already waits for the phrase %q", e.Phrase)
}

func (e *PhraseTakenError) Named() string {
	if e.By.Text == "" {
		return fmt.Sprintf("the automation %s already waits for the phrase %q", e.By.ID, e.Phrase)
	}
	return fmt.Sprintf("the automation %q (%s) already waits for the phrase %q", e.By.Text, e.By.ID, e.Phrase)
}

// holdsPhrases: its phrases are taken while it is enabled, also when paused or in error; not
// once it ended, its time passed or its file was changed outside vclu (it runs only after
// enabling again).
func (en Entry) holdsPhrases(now time.Time) bool {
	return en.Enabled && !en.Changed && en.Ended.IsZero() && (en.Ends.At <= 0 || now.Before(time.Unix(en.Ends.At, 0)))
}

// phrasesFree refuses code whose phrase an enabled automation other than id has. Called under
// the store's lock, the check and the save are one step.
func (e *Engine) phrasesFree(id, code string) error {
	mine := Phrases(code)
	if len(mine) == 0 {
		return nil
	}
	list, err := e.store.List()
	if err != nil {
		return err
	}
	wanted := map[string]string{}
	for _, p := range mine {
		wanted[normalizePhrase(p)] = p
	}
	for _, en := range list {
		if en.ID == id || !en.holdsPhrases(e.opts.Now()) {
			continue
		}
		for _, p := range Phrases(en.Code) {
			if m, ok := wanted[normalizePhrase(p)]; ok {
				by := Summary{ID: en.ID, Text: en.Text, Author: en.Author}
				by.Devices, _ = Devices(en.Code)
				return &PhraseTakenError{Phrase: m, By: by}
			}
		}
	}
	return nil
}

func clashReason(phrase string) string {
	return fmt.Sprintf("does not run: another enabled automation waits for the same phrase %q", phrase)
}

// clashes finds enabled automations that wait for the same phrase, which only files edited by
// hand bring: id → the phrase.
func clashes(list []Entry, now time.Time) map[string]string {
	first := map[string]string{} // normalized phrase → the first id with it
	out := map[string]string{}
	for _, en := range list {
		if !en.holdsPhrases(now) {
			continue
		}
		for _, p := range Phrases(en.Code) {
			n := normalizePhrase(p)
			if other, ok := first[n]; !ok {
				first[n] = en.ID
			} else if other != en.ID {
				out[other], out[en.ID] = p, p
			}
		}
	}
	return out
}

// syncClashes stops the automations that now share a phrase and starts those that no longer do,
// but id, which the caller starts itself. Only the engine goroutine calls it.
func (e *Engine) syncClashes(id string) {
	list, err := e.store.List()
	if err != nil {
		return
	}
	was := e.clash
	e.clash = clashes(list, e.opts.Now())
	for _, en := range list {
		_, before := was[en.ID]
		if _, now := e.clash[en.ID]; now != before && en.ID != id {
			e.core.remove(en.ID)
			e.startEntry(en)
		}
	}
}

// --- Running ---

// PhraseRun is what saying a phrase did. Unmatched, it says nothing more.
type PhraseRun struct {
	Matched bool
	Paused  bool // it matched, but the automation is paused: nothing ran
	ID      string
	Text    string
	Run     *Run
}

// RunPhrase runs the automation waiting for what actor said. may tells whether actor sees a
// device or, with control, has full access to it: one who may not gets the answer to an unknown
// phrase. With ErrBusy, or once ctx is done before the run, nothing ran.
func (e *Engine) RunPhrase(ctx context.Context, said, actor string, may func(path string, control bool) bool) (PhraseRun, error) {
	said = normalizePhrase(said)
	var res PhraseRun
	taken := false
	err := e.read(func() {
		taken = true
		if e.off.Load() || said == "" || ctx.Err() != nil {
			return
		}
		a, p, text := e.core.findPhrase(said, e.hasPhrases)
		if a == nil {
			if en, ok := e.pausedPhrase(said); ok && maySay(e.blockedDevices(en.Spec), func(path string) string {
				return e.opts.Access(en.Author, path)
			}, may) {
				res = PhraseRun{Matched: true, Paused: true, ID: en.ID, Text: en.Text}
			}
			return
		}
		blocked := map[string]bool{}
		for path, h := range a.byPath {
			blocked[path] = h.blocked
		}
		a.askLevels() // the run goes by the same answers
		if !maySay(blocked, a.level, may) || ctx.Err() != nil {
			a.levels = nil
			return
		}
		e.emit(a.spec.ID, "ran", actor, a.spec.Text)
		run := e.core.runPhrase(a, p, text)
		res = PhraseRun{Matched: true, ID: a.spec.ID, Text: a.spec.Text, Run: &run}
	})
	if err == nil && !taken { // vclu is shutting down
		err = ErrBusy
	}
	if err == nil && !res.Matched {
		err = ctx.Err()
	}
	return res, err
}

// maySay: someone runs an automation by its phrase when they have full access to each device it
// may control and see the others. Only an explicit read-only level asks less of them: hidden is
// also the answer when the access could not be read.
func maySay(blocked map[string]bool, level func(path string) string, may func(path string, control bool) bool) bool {
	for path, b := range blocked {
		if !may(path, !b && level(path) != LevelReadonly) {
			return false
		}
	}
	return true
}

func (e *Engine) blockedDevices(spec Spec) map[string]bool {
	paths, _ := Devices(spec.Code)
	infos := e.describe(spec)
	out := map[string]bool{}
	for _, p := range paths {
		out[p] = infos[p].Blocked
	}
	return out
}

// pausedPhrase finds the paused automation (all of them, or it alone by a safety limit) waiting
// for said.
func (e *Engine) pausedPhrase(said string) (Entry, bool) {
	for id, st := range e.core.status {
		if st != StatusPaused {
			continue
		}
		en, err := e.store.Get(id)
		if err != nil || !en.holdsPhrases(e.opts.Now()) {
			continue
		}
		for _, p := range Phrases(en.Code) {
			if normalizePhrase(p) == said {
				return en, true
			}
		}
	}
	return Entry{}, false
}

// hasPhrases: the phrases of id are its own by the store, which is ahead of what is loaded.
func (e *Engine) hasPhrases(id string) bool {
	en, err := e.store.Get(id)
	return err == nil && en.holdsPhrases(e.opts.Now())
}

// findPhrase finds the loaded automation waiting for said. Of two, the one that has the phrase
// by has: the other is old code (its file changed, or it is just being turned off).
func (c *core) findPhrase(said string, has func(id string) bool) (*automation, phraseTrigger, string) {
	type match struct {
		a    *automation
		p    phraseTrigger
		text string
	}
	var found []match
	for _, id := range c.sortedIDs() {
		for _, p := range c.autos[id].phrases {
			if t := p.waitsFor(said); t != "" {
				found = append(found, match{c.autos[id], p, t})
			}
		}
	}
	if len(found) > 1 {
		found = slices.DeleteFunc(found, func(m match) bool { return !has(m.a.spec.ID) })
	}
	if len(found) != 1 {
		return nil, phraseTrigger{}, ""
	}
	return found[0].a, found[0].p, found[0].text
}

// runPhrase runs p of a, said as its text, and returns the run as logged.
func (c *core) runPhrase(a *automation, p phraseTrigger, text string) Run {
	id := a.spec.ID
	c.runTrigger(a, "phrase "+text, p.fn)
	if l := c.runLogs[id]; len(l) > 0 {
		return l[len(l)-1]
	}
	return Run{}
}

// simulatePhrases runs each phrase() callback once, each from the state at the start, with the
// after() timers it leaves; its other triggers and other automations stay out. It adds to sim.
func (e *Engine) simulatePhrases(sim *Simulation, spec Spec, infos map[string]DeviceInfo, n int, expired func() bool) {
	for i := 0; i < n && len(sim.Runs) < simMaxRuns && !expired(); i++ {
		now := sim.From
		var echoes []Intent
		c := e.newCore(func() time.Time { return now }, func(_ string, in Intent) error {
			if in.Kind == "set" {
				echoes = append(echoes, in)
			}
			return nil
		})
		c.expired = expired
		if c.start(spec, infos) != nil || c.autos[spec.ID] == nil {
			continue
		}
		a := c.autos[spec.ID]
		p := a.phrases[i]
		c.runPhrase(a, p, p.texts[0])
		if c.autos[spec.ID] == a && !a.triggered {
			c.finishTriggers(a)
		}
		for len(sim.Runs)+len(c.runLogs[spec.ID]) < simMaxRuns && !expired() {
			if len(echoes) > 0 {
				in := echoes[0]
				echoes = echoes[1:]
				c.stateChanged(in.Path, in.Value)
				continue
			}
			next, ok := c.next()
			if !ok || next.After(sim.From.Add(simDefaultWindow)) {
				break
			}
			now = next
			c.advance()
		}
		sim.Runs = append(sim.Runs, c.runLogs[spec.ID]...)
		if now.After(sim.To) {
			sim.To = now
		}
		c.remove(spec.ID)
	}
}
