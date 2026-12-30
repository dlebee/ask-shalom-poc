package door

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dlebee/ask-shalom-poc/session"
)

const paneUse = `usage: pane "what you are doing" [60 or 17/540], or pane --page FILE.html ("" takes the page away)`

// Pane is the side of the pane script: it sends what the session wrote, and gives the exit code.
func Pane(dir string, args []string, problems io.Writer) int {
	news, err := paneNews(args)
	if err != nil {
		fmt.Fprintln(problems, "Ask Shalom:", err)
		return 2
	}
	c, err := net.DialTimeout("unix", socket(dir), 3*time.Second)
	if err != nil {
		fmt.Fprintln(problems, "Ask Shalom: the app isn't open, so there is no pane. Go on without it")
		return 1
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	var s Said
	err = json.NewEncoder(c).Encode(Ask{Session: os.Getenv("ASK_SHALOM_SESSION"), ID: os.Getenv("CLAUDE_CODE_SESSION_ID"), Pane: &news})
	if err == nil {
		err = json.NewDecoder(c).Decode(&s)
	}
	if err == nil && s.Error != "" {
		err = errors.New(s.Error)
	}
	if err != nil {
		fmt.Fprintln(problems, "Ask Shalom:", err)
		return 1
	}
	return 0
}

func paneNews(args []string) (session.PaneNews, error) {
	var n session.PaneNews
	if len(args) == 0 || len(args) > 2 {
		return n, errors.New(paneUse)
	}
	if args[0] == "--page" {
		if len(args) != 2 {
			return n, errors.New(paneUse)
		}
		at := args[1]
		if at != "" {
			if e := strings.ToLower(filepath.Ext(at)); e != ".html" && e != ".htm" {
				return n, errors.New("a page is an .html file")
			}
			at, _ = filepath.Abs(at)
			if st, err := os.Stat(at); err != nil || !st.Mode().IsRegular() {
				return n, fmt.Errorf("there is no file %s to show", at)
			}
		}
		n.Page = &at
		return n, nil
	}
	n.Note = strings.Join(strings.Fields(args[0]), " ")
	if r := []rune(n.Note); len(r) > 120 {
		n.Note = string(r[:120]) + "…"
	}
	if len(args) == 1 || args[1] == "" {
		return n, nil
	}
	if a, b, ok := strings.Cut(args[1], "/"); ok {
		done, err := strconv.Atoi(strings.TrimSpace(a))
		total, err2 := strconv.Atoi(strings.TrimSpace(b))
		if err != nil || err2 != nil || done < 0 || total < 1 || done > total {
			return n, errors.New("how far is a count like 17/540")
		}
		p := done * 100 / total
		n.Count, n.Percent = &session.Count{Done: done, Total: total}, &p
		return n, nil
	}
	p, err := strconv.Atoi(strings.TrimSuffix(args[1], "%"))
	if err != nil || p < 0 || p > 100 {
		return n, errors.New("how far is a percentage from 0 to 100, or a count like 17/540")
	}
	n.Percent = &p
	return n, nil
}
