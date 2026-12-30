package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"hash/fnv"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

// This file counts what was used, from the files Claude Code keeps of its conversations. They can be tens of gigabytes, so
// each is read once: its numbers are kept, never its words, and when it has grown only the new end is read.
//
// Every answer counts once, though it is in the files several times:
//   - An answer has one line for each of its parts, all with the answer's id and its numbers of tokens. The first
//     line counts them, the others bring their tools, and what they have more: some are written before the end.
//   - A fork's file begins with a copy of the conversation so far. The copied lines keep the sessionId of the session they
//     were said in, so they count there and not in the fork. Where that session has no file any more, they count
//     in the file that has most of it.
//   - Some forks give the copied lines their own sessionId. So the ids of all answers are compared too (claim), and one that
//     several files call their own counts in the file that was made first. The others are read once more without it.
//   - Sub-agents have files of their own, under a folder named after their session. The same goes for them.
//
// Time at work goes from what started a turn to the last line of the answer, step by step. A step longer than longestStep
// counts as that long: the computer slept, or something waited for the user. Which tool results came when isn't looked at,
// so a tool's time is part of the step to the answer after it.

const (
	countsVersion = 1 // of the file with the numbers; another one is not used, and all is read again
	longestStep   = 10 * time.Minute
	countAtOnce   = 4   // files; the rest of the computer is for the user
	headSize      = 600 // bytes of a line that tell if it matters
	countSaves    = 15 * time.Second
)

// tally are the numbers of one session in one file.
type tally struct {
	First int64                    `json:"first,omitempty"` // ms
	Last  int64                    `json:"last,omitempty"`
	Days  map[string]*session.Used `json:"days,omitempty"`
	Side  map[string]*session.Used `json:"side,omitempty"` // of sub-agents, in the session's own file, as older versions had them
}

func (t *tally) at(when time.Time, side bool) *session.Used {
	ms := when.UnixMilli()
	if t.First == 0 || ms < t.First {
		t.First = ms
	}
	t.Last = max(t.Last, ms)
	days := &t.Days
	if side {
		days = &t.Side
	}
	if *days == nil {
		*days = map[string]*session.Used{}
	}
	day := when.Local().Format(time.DateOnly)
	if (*days)[day] == nil {
		(*days)[day] = &session.Used{}
	}
	return (*days)[day]
}

func (t *tally) answers() (n int) {
	for _, d := range t.Days {
		n += d.Answers
	}
	for _, d := range t.Side {
		n += d.Answers
	}
	return n
}

// countedFile is all that is kept of a file.
type countedFile struct {
	Size int64  `json:"size"`
	Mod  int64  `json:"mod"`  // ns
	Done int64  `json:"done"` // bytes read, whole lines only
	End  uint32 `json:"end"`  // sum of the last of those, to see that it is still the same file
	// Dir is where the session was started, Folder the project that is in: kept, as a worktree is often gone later.
	Dir      string            `json:"dir,omitempty"`
	Folder   string            `json:"folder,omitempty"`
	Title    string            `json:"title,omitempty"`
	Own      tally             `json:"own"`
	Others   map[string]*tally `json:"others,omitempty"`  // copied from other sessions, by their id
	Step     int64             `json:"step,omitempty"`    // ms, of the last line that counts for time at work
	Answers  answerIDs         `json:"answers,omitempty"` // its own, also those in Copied
	Copied   answerIDs         `json:"copied,omitempty"`  // of those, the ones that count in another file
	Latest   session.Tokens    `json:"latest,omitzero"`   // of the answer read last, and LatestID which that is
	LatestID uint64            `json:"latestId,omitempty"`
	Born     int64             `json:"born"` // ns
}

// answerIDs are short sums of the ids of answers. There are very many, so they are kept as bytes.
type answerIDs []uint64

func (a answerIDs) MarshalJSON() ([]byte, error) {
	b := make([]byte, 0, 8*len(a))
	for _, n := range a {
		b = binary.LittleEndian.AppendUint64(b, n)
	}
	return json.Marshal(b)
}

func (a *answerIDs) UnmarshalJSON(j []byte) error {
	var b []byte
	if err := json.Unmarshal(j, &b); err != nil {
		return err
	}
	*a = make(answerIDs, 0, len(b)/8)
	for ; len(b) >= 8; b = b[8:] {
		*a = append(*a, binary.LittleEndian.Uint64(b))
	}
	return nil
}

type counts struct {
	mu    sync.Mutex // held while reading: whoever comes meanwhile waits, and then has little to do
	path  string
	files map[string]*countedFile
}

type countsFile struct {
	Version int                     `json:"version"`
	Files   map[string]*countedFile `json:"files"`
}

func (k *counts) load() {
	if k.files != nil {
		return
	}
	k.files = map[string]*countedFile{}
	b, err := os.ReadFile(k.path)
	var f countsFile
	if err == nil && json.Unmarshal(b, &f) == nil && f.Version == countsVersion && f.Files != nil {
		k.files = f.Files
	}
}

func (k *counts) save() error {
	b, err := json.Marshal(countsFile{countsVersion, k.files})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(k.path), 0o700); err != nil {
		return err
	}
	tmp := k.path + ".new"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, k.path)
}

// projectsDir is where Claude Code keeps its conversations.
func projectsDir(home string) string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		dir = filepath.Join(home, ".claude")
	}
	return filepath.Join(dir, "projects")
}

// conversations are the files of sessions and of their sub-agents: projects/<folder>/<session>.jsonl, and
// projects/<folder>/<session>/subagents/, there or deeper, agent-<id>.jsonl.
func conversations(root string) []string {
	out, _ := filepath.Glob(filepath.Join(root, "*", "*.jsonl"))
	subs, _ := filepath.Glob(filepath.Join(root, "*", "*", "subagents"))
	for _, d := range subs {
		_ = filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
			if err == nil && !e.IsDir() && strings.HasPrefix(e.Name(), "agent-") && strings.HasSuffix(p, ".jsonl") {
				out = append(out, p)
			}
			return nil
		})
	}
	return out
}

// sessionOf is the session a file is of, and for a sub-agent's its own id.
func sessionOf(path string) (id, agent string) {
	name := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	if before, _, ok := strings.Cut(filepath.ToSlash(path), "/subagents/"); ok {
		return filepath.Base(before), name
	}
	return name, ""
}

// update reads what is new. A file that is gone keeps its numbers: Claude Code deletes old conversations by itself.
func (k *counts) update(ctx context.Context, root, home string, progress func(done, total int)) error {
	k.load()
	var jobs []countJob
	for _, p := range conversations(root) {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if was := k.files[p]; was == nil || was.Size != st.Size() || was.Mod != st.ModTime().UnixNano() {
			jobs = append(jobs, countJob{p, was, st.Size()})
		}
	}
	if len(jobs) == 0 {
		return nil
	}
	k.read(ctx, jobs, home, progress)
	if ctx.Err() == nil {
		k.read(ctx, k.claim(), home, nil)
	}
	return errors.Join(ctx.Err(), k.save())
}

type countJob struct {
	path string
	was  *countedFile // nil: all of it
	size int64
}

// read reads several files at the same time.
func (k *counts) read(ctx context.Context, jobs []countJob, home string, progress func(done, total int)) {
	// The big ones first, so that not one worker is left with the biggest at the end.
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].size > jobs[j].size })
	if progress != nil {
		progress(0, len(jobs))
	}
	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		done  int
		saved = time.Now()
		next  = make(chan countJob)
	)
	for range min(countAtOnce, len(jobs)) {
		wg.Go(func() {
			for j := range next {
				f, err := countFile(ctx, j.path, j.was, home)
				mu.Lock()
				if err == nil {
					k.files[j.path] = f
				}
				done++
				if progress != nil {
					progress(done, len(jobs))
				}
				if time.Since(saved) > countSaves { // a long first time isn't lost when the app is closed
					_ = k.save()
					saved = time.Now()
				}
				mu.Unlock()
			}
		})
	}
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		next <- j
	}
	close(next)
	wg.Wait()
}

// claim finds the answers that several files have as their own, and returns the files to read again without them. The
// file that was made first keeps them, and a session's goes before a sub-agent's, which can begin with a copy too.
func (k *counts) claim() []countJob {
	paths := make([]string, 0, len(k.files))
	for p := range k.files {
		paths = append(paths, p)
	}
	sort.Slice(paths, func(i, j int) bool {
		_, a := sessionOf(paths[i])
		_, b := sessionOf(paths[j])
		x, y := k.files[paths[i]].Born, k.files[paths[j]].Born
		if (a == "") != (b == "") {
			return a == ""
		}
		return x < y || x == y && paths[i] < paths[j]
	})
	taken := map[uint64]bool{}
	var again []countJob
	for _, p := range paths {
		f := k.files[p]
		var copied answerIDs
		for _, n := range f.Answers {
			if taken[n] {
				copied = append(copied, n)
			}
			taken[n] = true
		}
		if !slices.Equal(copied, f.Copied) {
			if _, err := os.Stat(p); err == nil {
				again = append(again, countJob{p, &countedFile{Copied: copied}, f.Size})
			}
		}
	}
	return again
}

// countFile goes on with a file where was ends, or reads all of it.
func countFile(ctx context.Context, path string, was *countedFile, home string) (*countedFile, error) {
	in, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return nil, err
	}
	f := &countedFile{}
	if was != nil && was.Done <= st.Size() && was.End == endOf(in, was.Done) {
		b, _ := json.Marshal(was) // a copy: was stays whole if this is cut short
		if err := json.Unmarshal(b, f); err != nil {
			return nil, err
		}
	}
	if _, err := in.Seek(f.Done, io.SeekStart); err != nil {
		return nil, err
	}
	id, agent := sessionOf(path)
	r := reading{f: f, id: id, agent: agent != "", known: map[uint64]bool{}, copied: map[uint64]bool{}}
	for _, a := range f.Answers {
		r.known[a] = true
	}
	for _, a := range f.Copied {
		r.copied[a] = true
	}
	if err := r.lines(ctx, bufio.NewReaderSize(in, 256<<10)); err != nil {
		return nil, err
	}
	if f.Folder == "" && f.Dir != "" {
		f.Folder = here.Project(here.Real(f.Dir), home)
	}
	r.count()
	f.Size, f.Mod, f.Born, f.End = st.Size(), st.ModTime().UnixNano(), born(st), endOf(in, f.Done)
	return f, nil
}

func endOf(f io.ReaderAt, done int64) uint32 {
	b := make([]byte, min(256, done))
	_, _ = f.ReadAt(b, done-int64(len(b)))
	return crc32.ChecksumIEEE(b)
}

// reading is a file being read.
type reading struct {
	f      *countedFile
	id     string
	agent  bool
	known  map[uint64]bool // answers
	copied map[uint64]bool // answers that count elsewhere
	asked  []openAsk
}

// openAsk is a message of the user without an answer so far: only that shows if it was copied together with it.
type openAsk struct {
	of *tally
	at time.Time
}

func (r *reading) count() {
	for _, a := range r.asked {
		a.of.at(a.at, false).Messages++
	}
	r.asked = nil
}

// lines reads whole lines. Most of a file are results of tools and Claude Code's own records: those are passed over without
// being kept or parsed. A last line without an end is still being written, and is read the next time.
func (r *reading) lines(ctx context.Context, in *bufio.Reader) error {
	var line []byte
	for n := 0; ; n++ {
		if n%1000 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		line = line[:0]
		size, first, keep := int64(0), true, false
		for {
			b, err := in.ReadSlice('\n')
			size += int64(len(b))
			if first {
				keep, first = matters(b[:min(len(b), headSize)]), false
			}
			if err == nil && keep && len(line) == 0 {
				r.line(b) // all of it is in the buffer: no copy
				break
			}
			if keep {
				line = append(line, b...)
			}
			if err == bufio.ErrBufferFull {
				continue
			}
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			if keep {
				r.line(line)
			}
			break
		}
		r.f.Done += size
	}
}

var (
	ofTool     = [][]byte{[]byte(`"tool_use_id":"`), []byte(`"type":"tool_result"`)}
	typeFirst  = []byte(`{"type":"`)
	attachment = []byte(`"type":"attachment"`)
	attached   = []byte(`"attachment":{`)
	queued     = []byte(`"queued_command"`)
	typesRead  = [][]byte{[]byte(`user"`), []byte(`assistant"`), []byte(`custom-title"`), []byte(`attachment"`)}
)

// matters tells from the beginning of a line if it has to be parsed. In doubt it does: a line in a new order costs time, not
// numbers. What people wrote can't look like these, as its quotes are escaped.
func matters(head []byte) bool {
	if rest, ok := bytes.CutPrefix(head, typeFirst); ok {
		read := false
		for _, t := range typesRead {
			read = read || bytes.HasPrefix(rest, t)
		}
		if !read {
			return false
		}
	}
	if (bytes.Contains(head, attachment) || bytes.Contains(head, attached)) && !bytes.Contains(head, queued) {
		return false
	}
	// An answer's own line can have the word in its text only, and there it is escaped.
	return !bytes.Contains(head, ofTool[0]) && !bytes.Contains(head, ofTool[1])
}

// noWords are texts in the user's place that aren't the user's: Claude Code's notes, and that something was stopped.
var noWords = regexp.MustCompile(`^(<(task-notification|bash-|local-command-|command-|user-prompt-submit-hook|teammate-message|cross-session-message)|\[Request interrupted)`)

func (r *reading) line(b []byte) {
	var l struct {
		Type    string    `json:"type"`
		Title   string    `json:"customTitle"`
		At      time.Time `json:"timestamp"`
		Session string    `json:"sessionId"`
		CWD     string    `json:"cwd"`
		Side    bool      `json:"isSidechain"`
		Failed  bool      `json:"isApiErrorMessage"`
		Origin  struct {
			Kind string `json:"kind"`
		} `json:"origin"`
		Message struct {
			ID      string          `json:"id"`
			Model   string          `json:"model"`
			Content json.RawMessage `json:"content"`
			Usage   struct {
				In    int64 `json:"input_tokens"`
				Out   int64 `json:"output_tokens"`
				Wrote int64 `json:"cache_creation_input_tokens"`
				Read  int64 `json:"cache_read_input_tokens"`
			} `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(b, &l) != nil {
		return
	}
	if l.Type == "custom-title" {
		r.f.Title = strings.Join(strings.Fields(l.Title), " ")
		return
	}
	if l.At.IsZero() || l.Type != "user" && l.Type != "assistant" && l.Type != "attachment" {
		return
	}
	of := &r.f.Own
	if l.Session != "" && l.Session != r.id {
		if r.f.Others == nil {
			r.f.Others = map[string]*tally{}
		}
		if of = r.f.Others[l.Session]; of == nil {
			of = &tally{}
			r.f.Others[l.Session] = of
		}
	}
	if r.f.Dir == "" || of == &r.f.Own && r.f.Own.First == 0 { // a fork may work elsewhere than what it was copied from
		if l.CWD != "" && l.CWD != r.f.Dir {
			r.f.Dir, r.f.Folder = l.CWD, ""
		}
	}
	ms := l.At.UnixMilli()
	side := l.Side && !r.agent

	if l.Type != "assistant" {
		if !side {
			r.f.Step = ms
		}
		if r.agent || side { // what a sub-agent is told is the session's
			return
		}
		for _, m := range entry(b, &calls{open: map[string]call{}}) {
			k := l.Origin.Kind
			if m.Role == session.RoleYou && !noWords.MatchString(m.Text) && !ofClaudes.Match(l.Message.Content) && (l.Type == "attachment" || k == "" || k == "human" || throughUs(l.Message.Content)) {
				r.asked = append(r.asked, openAsk{of, l.At})
				break
			}
		}
		return
	}

	m := l.Message
	if l.Failed || m.Model == "" || m.Model[0] == '<' { // Claude Code's own words, such as that there was no connection
		return
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(m.ID))
	n := h.Sum64()
	own := of == &r.f.Own
	fresh := m.ID == "" || !r.known[n]
	r.known[n] = true
	if fresh && own && m.ID != "" {
		r.f.Answers = append(r.f.Answers, n)
	}
	if own && r.copied[n] {
		r.asked, r.f.Step = nil, max(r.f.Step, ms)
		return
	}
	r.count()
	day := of.at(l.At, side)
	if !side {
		if step := time.Duration(ms-r.f.Step) * time.Millisecond; r.f.Step > 0 && step > 0 {
			day.Work += min(step, longestStep).Milliseconds()
		}
		r.f.Step = max(r.f.Step, ms)
	}
	var parts []struct {
		Type string `json:"type"`
		Name string `json:"name"`
	}
	_ = json.Unmarshal(m.Content, &parts)
	for _, p := range parts {
		if p.Type == "tool_use" && p.Name != "" {
			day.Use(p.Name, 1)
		}
	}
	now := session.Tokens{Input: m.Usage.In, Output: m.Usage.Out, Written: m.Usage.Wrote, Read: m.Usage.Read}
	switch {
	case fresh:
		day.Answers++
		day.Spend(m.Model, now)
		r.f.Latest, r.f.LatestID = now, n
	case n == r.f.LatestID:
		was := r.f.Latest
		more := session.Tokens{Input: max(0, now.Input-was.Input), Output: max(0, now.Output-was.Output), Written: max(0, now.Written-was.Written), Read: max(0, now.Read-was.Read)}
		if more != (session.Tokens{}) {
			day.Spend(m.Model, more)
			r.f.Latest.Add(more)
		}
	}
}

// throughUs: the user said it in Ask Shalom, which passed it on.
func throughUs(content json.RawMessage) bool {
	var text string
	return json.Unmarshal(content, &text) == nil && passedOn.MatchString(strings.TrimSpace(reminder.ReplaceAllString(text, "")))
}

func (c *client) Counts() bool { return true }

// Stats are the numbers of all sessions there are files of, or were since the numbers are kept. Like in the list, what ran in
// temporary folders and Ask Shalom's own helpers are left out.
func (c *client) Stats(ctx context.Context, progress func(done, total int)) ([]session.Stats, error) {
	k := &c.c.counts
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.update(ctx, projectsDir(c.c.home), c.c.home, progress); err != nil && ctx.Err() != nil {
		return nil, err
	}
	rows, _ := c.c.list(ctx) // without it they go by what they were last called
	c.c.mu.Lock()
	titles := map[string]string{}
	for _, r := range c.c.records() {
		titles[r.Claude] = r.Title
	}
	c.c.mu.Unlock()
	return k.stats(rows, titles, c.c.home, c.c.leftOut), nil
}

func (k *counts) stats(rows []row, titles map[string]string, home string, leftOut func(name, dir string) bool) []session.Stats {
	type sum struct {
		session.Stats
		title string
	}
	all := map[string]*sum{}
	get := func(id string) *sum {
		if all[id] == nil {
			all[id] = &sum{Stats: session.Stats{ID: id, Days: map[string]session.Used{}, HelperDays: map[string]session.Used{}}}
		}
		return all[id]
	}
	put := func(s *sum, t *tally, agent bool) {
		if t.First > 0 && (s.First == 0 || t.First < s.First) {
			s.First = t.First
		}
		s.Last = max(s.Last, t.Last)
		into := func(days map[string]session.Used, from map[string]*session.Used) {
			for d, u := range from {
				sum := days[d]
				sum.Add(*u)
				days[d] = sum
			}
		}
		if agent {
			into(s.HelperDays, t.Days)
		} else {
			into(s.Days, t.Days)
		}
		into(s.HelperDays, t.Side)
	}

	// A sub-agent is known by its session's id and its own.
	key := func(id, agent string) string { return id + "/" + agent }
	have := map[string]bool{}
	paths := make([]string, 0, len(k.files))
	for p, f := range k.files {
		paths = append(paths, p)
		if f.Own.First > 0 {
			have[key(sessionOf(p))] = true
		}
	}
	sort.Strings(paths)
	type copied struct {
		from string // the session whose file has it
		t    *tally
	}
	lost := map[string]copied{}
	counted := map[string]bool{}
	for _, p := range paths {
		f := k.files[p]
		id, agent := sessionOf(p)
		s := get(id)
		if agent == "" {
			s.Path, s.title = f.Folder, f.Title
		} else if s.Path == "" {
			s.Path = f.Folder
		}
		if me := key(id, agent); f.Own.First > 0 && !counted[me] { // the same session under two folders: it was moved
			counted[me] = true
			put(s, &f.Own, agent != "")
			if agent != "" {
				s.Helpers++
			}
		}
		for of, t := range f.Others {
			if o := key(of, agent); !have[o] && (lost[o].t == nil || t.answers() > lost[o].t.answers()) {
				lost[o] = copied{id, t}
			}
		}
	}
	for o, l := range lost {
		put(get(l.from), l.t, !strings.HasSuffix(o, "/"))
	}

	listed, names := map[string]row{}, map[string]string{}
	for _, r := range rows {
		listed[r.id], names[r.dir] = r, r.Workspace
	}
	dirs := map[string]string{}
	var out []session.Stats
	for id, s := range all {
		name := s.title
		if t := titles[id]; t != "" {
			name = t
		}
		if r, ok := listed[id]; ok {
			name, s.Path, s.Listed = r.Name, r.dir, true
		}
		if name == "" {
			name = "session " + short(id)
		}
		if s.Last == 0 || s.Path == "" || leftOut(name, s.Path) || leftOut(s.title, s.Path) {
			continue
		}
		s.Name = name
		dirs[s.Path] = ""
		out = append(out, s.Stats)
	}
	here.NameDirs(dirs, home)
	for i := range out {
		if out[i].Workspace = names[out[i].Path]; out[i].Workspace == "" { // the list's name for a folder is the one to go by
			out[i].Workspace = dirs[out[i].Path]
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last > out[j].Last })
	return out
}
