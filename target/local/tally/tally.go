// Package tally keeps the numbers of what sessions used, for programs whose files say it plainly. (Claude Code's don't: see
// target/local/claude/count.go.) A file is read again only when it changed. Its numbers stay when it is gone, never its
// words, but for the session's name.
package tally

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
	"github.com/dlebee/ask-shalom-poc/target/local/here"
)

const (
	version = 1 // of the file with the numbers; another one is not used, and all is read again
	// LongestStep is what a step counts as at most: the computer slept, or something waited for the user.
	LongestStep = 10 * time.Minute
)

// File is all that is kept of one of a program's files.
type File struct {
	Size int64 `json:"size"`
	Mod  int64 `json:"mod"`            // ns
	Done int64 `json:"done,omitempty"` // bytes read, whole lines only, of one that only grows

	ID     string `json:"id"`               // of its session
	Parent string `json:"parent,omitempty"` // it is a sub-agent of that one
	Dir    string `json:"dir,omitempty"`    // where it worked, and Folder the project that is in: a worktree is often gone later
	Folder string `json:"folder,omitempty"`
	Name   string `json:"name,omitempty"` // what it was last called
	Turn   int64  `json:"turn,omitempty"` // ms, of the last line of a turn that is going on

	First int64                    `json:"first,omitempty"` // ms
	Last  int64                    `json:"last,omitempty"`
	Days  map[string]*session.Used `json:"days,omitempty"`
}

// At is the day's numbers, to add to.
func (f *File) At(when time.Time) *session.Used {
	ms := when.UnixMilli()
	if f.First == 0 || ms < f.First {
		f.First = ms
	}
	f.Last = max(f.Last, ms)
	if f.Days == nil {
		f.Days = map[string]*session.Used{}
	}
	day := when.Local().Format(time.DateOnly)
	if f.Days[day] == nil {
		f.Days[day] = &session.Used{}
	}
	return f.Days[day]
}

// Lines gives read the lines that came since the last time. One that is still being written waits for the next.
func (f *File) Lines(path string, read func(line []byte)) error {
	r, err := os.Open(path)
	if err != nil {
		return err
	}
	defer r.Close()
	if _, err := r.Seek(f.Done, io.SeekStart); err != nil {
		return err
	}
	b := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := b.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		read(line)
		f.Done += int64(len(line))
	}
}

// Book has the numbers of one program. Path is where they are kept.
type Book struct {
	Path string

	mu    sync.Mutex
	files map[string]*File
}

// Listed is a session in the program's list.
type Listed struct{ ID, Name, Workspace, Dir string }

type kept struct {
	Version int              `json:"version"`
	Files   map[string]*File `json:"files"`
}

// Stats reads what is new in the files, given by a name that stays when one is moved, and tells the numbers of all sessions.
// One that shrank is read from its beginning.
func (b *Book) Stats(ctx context.Context, files map[string]string, read func(path string, f *File) error, listed []Listed, home string, leftOut func(dir string) bool, progress func(done, total int)) ([]session.Stats, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.files == nil {
		var k kept
		if j, err := os.ReadFile(b.Path); err == nil && json.Unmarshal(j, &k) == nil && k.Version == version {
			b.files = k.Files
		}
		if b.files == nil {
			b.files = map[string]*File{}
		}
	}
	news, n := false, 0
	var failed error
	for name, path := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if progress != nil {
			progress(n, len(files))
		}
		n++
		s, err := os.Stat(path)
		if err != nil {
			continue // deleted meanwhile
		}
		had := b.files[name]
		if had != nil && had.Size == s.Size() && had.Mod == s.ModTime().UnixNano() {
			continue
		}
		f := &File{}
		if had != nil && had.Done > 0 && s.Size() >= had.Done {
			f = had
		} else if had != nil {
			f.Name = had.Name
		}
		if err := read(path, f); err != nil {
			failed = err // what was known of it stays; it is tried again
			continue
		}
		f.Size, f.Mod = s.Size(), s.ModTime().UnixNano()
		if f.Folder == "" && f.Dir != "" {
			f.Dir = here.Real(f.Dir)
			f.Folder = here.Project(f.Dir, home)
		}
		b.files[name], news = f, true
	}
	byID := map[string]Listed{}
	for _, l := range listed {
		byID[l.ID] = l
	}
	for _, f := range b.files {
		if l, ok := byID[f.ID]; ok && f.Name != l.Name {
			f.Name, news = l.Name, true
		}
	}
	if news {
		if err := here.Keep(b.Path, kept{version, b.files}); err != nil {
			failed = err
		}
	}
	out := b.sum(byID, home, leftOut)
	if len(out) == 0 && failed != nil {
		return nil, failed
	}
	return out, nil
}

func (b *Book) sum(listed map[string]Listed, home string, leftOut func(dir string) bool) []session.Stats {
	parent := map[string]string{}
	for _, f := range b.files {
		parent[f.ID] = f.Parent
	}
	all := map[string]*session.Stats{}
	names := make([]string, 0, len(b.files))
	for n := range b.files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		f := b.files[n]
		if f.ID == "" || f.Last == 0 || leftOut(f.Dir) {
			continue
		}
		root := f.ID
		for up := 0; parent[root] != "" && up < 20; up++ {
			root = parent[root]
		}
		s := all[root]
		if s == nil {
			s = &session.Stats{ID: root, Days: map[string]session.Used{}, HelperDays: map[string]session.Used{}}
			all[root] = s
		}
		if s.First == 0 || f.First < s.First {
			s.First = f.First
		}
		s.Last = max(s.Last, f.Last)
		days := s.Days
		if root == f.ID {
			s.Path, s.Name = f.Folder, f.Name
		} else {
			days = s.HelperDays
			s.Helpers++
			if s.Path == "" {
				s.Path = f.Folder
			}
		}
		for d, u := range f.Days {
			sum := days[d]
			sum.Add(*u)
			days[d] = sum
		}
	}
	dirs, workspaces := map[string]string{}, map[string]string{}
	for _, l := range listed {
		workspaces[l.Dir] = l.Workspace
	}
	out := []session.Stats{}
	for id, s := range all {
		if l, ok := listed[id]; ok {
			s.Name, s.Path, s.Listed = l.Name, l.Dir, true
		}
		if s.Name == "" {
			s.Name = "session " + id[max(0, len(id)-4):]
		}
		dirs[s.Path] = ""
		out = append(out, *s)
	}
	here.NameDirs(dirs, home)
	for i := range out {
		if out[i].Workspace = workspaces[out[i].Path]; out[i].Workspace == "" { // the list's name for a folder is the one to go by
			out[i].Workspace = dirs[out[i].Path]
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last > out[j].Last })
	return out
}
