// Package files finds the files a session made or talks about, in its conversation. Agents don't list
// their files, but they do say which ones they write, and name the ones they want you to see.
package files

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/dlebee/ask-shalom-poc/session"
)

type File struct {
	// Path is as the agent has it: absolute, under ~, or relative to its work folder.
	Path string `json:"path"`
	Name string `json:"name"`
	Kind string `json:"kind"` // page, image, pdf, doc, data, code
	// Listed: worth showing as one of the session's files. The others are only clickable where named.
	Listed bool `json:"listed"`
}

var kinds = map[string]string{
	"html": "page", "htm": "page", "pdf": "pdf", "md": "doc", "txt": "doc", "log": "doc",
	"png": "image", "jpg": "image", "jpeg": "image", "gif": "image", "webp": "image", "svg": "image",
	"csv": "data", "tsv": "data", "json": "data", "yaml": "data", "yml": "data", "toml": "data", "xml": "data",
}

var codeExt = strings.Fields("go ts tsx js jsx mjs cjs py rs c h cc cpp hpp m java kt swift rb php sh bash zsh sql css scss vue svelte lua zig sol proto tf ini cfg conf mod sum lock diff patch")

// Kind is what a file is, by its extension; "" when it isn't one we show.
func Kind(p string) string {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(p), "."))
	if k := kinds[ext]; k != "" {
		return k
	}
	if slices.Contains(codeExt, ext) {
		return "code"
	}
	return ""
}

var (
	// A tool line that writes a file, and one that only reads it.
	wrote = regexp.MustCompile(`^(?:Write|Edit|MultiEdit|NotebookEdit|EditNotebook|Create|StrReplace)\b[^:\n]*: (\S[^\n]*?)(?: \([^()\n]*\))?$`)
	read  = regexp.MustCompile(`^Read\b[^:\n]*: (\S[^\n]*?)(?: \([^()\n]*\))?$`)
	// A path in prose: with a known extension, and not part of a web address.
	named = regexp.MustCompile("(?:^|[\\s`\"'(\\[<*])((?:~/|/|\\.{1,2}/)?[\\w@+-][\\w.@+-]*(?:/[\\w.@+-]+)*\\.[A-Za-z][A-Za-z0-9]{0,5})(?:$|[\\s`\"')\\]>*:,;.!?])")
)

// A picture the user sent with a message, in the words the app puts it in (Pictures.tsx).
var sentAlong = regexp.MustCompile(`\[picture, open it to see it: ([^\]\n]+)\]`)

// secret folders hold logins and keys: never offered, whatever an agent says.
var secret = regexp.MustCompile(`(^|/)\.(ssh|grok|claude|cursor|config|aws|kube|gnupg|docker|netrc|env)(/|$|\.)`)

// Secret says a path may hold a login or a key.
func Secret(p string) bool { return secret.MatchString(p) }

// Find returns the files of a conversation, the last mentioned first.
func Find(msgs []session.Message) []File {
	var out []File
	add := func(p string, made bool) {
		p = strings.TrimSpace(p)
		k := Kind(p)
		if k == "" || secret.MatchString(p) || strings.ContainsAny(p, "\x00\n") {
			return
		}
		// A bare name is the file with that name seen before, if there is just one.
		if !strings.Contains(p, "/") {
			var same []int
			for i, f := range out {
				if f.Name == p {
					same = append(same, i)
				}
			}
			if len(same) == 1 {
				p = out[same[0]].Path
			} else if k == "code" || k == "data" {
				return // `config.json` in prose is seldom a file you could open from here
			}
		}
		f := File{Path: p, Name: path.Base(p), Kind: k, Listed: made}
		if i := slices.IndexFunc(out, func(x File) bool { return x.Path == p }); i >= 0 {
			f.Listed = f.Listed || out[i].Listed
			out = slices.Delete(out, i, i+1)
		}
		out = append(out, f)
	}
	for _, m := range msgs {
		switch m.Role {
		case session.RoleYou:
			for _, x := range sentAlong.FindAllStringSubmatch(m.Text, -1) {
				if Kind(x[1]) == "image" {
					add(x[1], false)
				}
			}
		case session.RoleTool:
			if x := wrote.FindStringSubmatch(m.Text); x != nil {
				add(x[1], true)
			} else if x := read.FindStringSubmatch(m.Text); x != nil {
				add(x[1], false)
			}
		case session.RoleAgent:
			for _, l := range strings.Split(m.Text, "\n") {
				// One match can end where the next begins, so look again from there.
				for {
					x := named.FindStringSubmatchIndex(l)
					if x == nil {
						break
					}
					p := l[x[2]:x[3]]
					k := Kind(p)
					// Pages, also in Markdown, pictures and PDFs are made to be looked at, however they were made.
					add(p, (k == "page" || strings.EqualFold(path.Ext(p), ".md") || k == "pdf" || k == "image") && strings.Contains(p, "/"))
					l = l[x[3]:]
				}
			}
		}
	}
	slices.Reverse(out)
	return out
}

// Pick is the file someone means: by path or name or part of the name, else the last page, picture or
// PDF, else the last listed.
func Pick(fs []File, want string) (File, bool) {
	want = strings.ToLower(strings.TrimSpace(want))
	if want != "" {
		for _, test := range []func(File) bool{
			func(f File) bool { return strings.ToLower(f.Path) == want || strings.ToLower(f.Name) == want },
			func(f File) bool { return f.Listed && strings.Contains(strings.ToLower(f.Name), want) },
		} {
			if i := slices.IndexFunc(fs, test); i >= 0 {
				return fs[i], true
			}
		}
	}
	for _, test := range []func(File) bool{
		func(f File) bool { return f.Listed && (f.Kind == "page" || f.Kind == "pdf" || f.Kind == "image") },
		func(f File) bool { return f.Listed },
	} {
		if i := slices.IndexFunc(fs, test); i >= 0 {
			return fs[i], true
		}
	}
	return File{}, false
}
