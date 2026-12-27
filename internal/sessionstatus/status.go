// Package sessionstatus is the controllers' side of the session service's status listener
// (session.RouteStatus): read it, and copy it into an Agent's status. Both controllers use it.
package sessionstatus

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	v1 "github.com/dlebee/ask-shalom-poc/api/v1"
	"github.com/dlebee/ask-shalom-poc/session"
)

var client = &http.Client{Timeout: 3 * time.Second}

// Get reads http://ADDR/v1/status.
func Get(ctx context.Context, addr string) (session.Status, error) {
	var st session.Status
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+session.RouteStatus, nil)
	if err != nil {
		return st, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return st, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return st, fmt.Errorf("%s: %s", session.RouteStatus, resp.Status)
	}
	return st, json.NewDecoder(resp.Body).Decode(&st)
}

// Apply copies login and sessions into st. Checked keeps its old time when the login state is the
// same, so a status write happens only when something changed.
func Apply(got session.Status, st *v1.AgentStatus) {
	if st.Login == nil || st.Login.State != got.Login {
		now := time.Now().UTC().Truncate(time.Second)
		st.Login = &v1.LoginStatus{State: got.Login, Checked: &now}
	}
	st.Sessions = nil
	for _, s := range got.Sessions {
		st.Sessions = append(st.Sessions, v1.SessionBrief{Name: s.Name, State: v1.SessionState(s.State)})
	}
}
