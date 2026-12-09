package togglclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// focusBaseURL is the public API of the new Toggl (app.toggl.com). It is used
// instead of the Track API when TOGGL_FOCUS_API_KEY is set.
const focusBaseURL = "https://focus.toggl.com/api"

const (
	focusPerPage  = 100
	focusMaxPages = 50
)

// focusEntry is the subset of a Focus time entry we need. Planned-only entries
// have no start/duration; a running entry has a start but no duration.
type focusEntry struct {
	ID          int64   `json:"id"`
	Description string  `json:"description"`
	Start       *string `json:"start"`
	Duration    *int64  `json:"duration"`
	ProjectID   *int64  `json:"project_id"`
	WorkspaceID int64   `json:"workspace_id"`
}

type focusPage struct {
	Data []focusEntry `json:"data"`
}

func newFocus(key string) (*Client, error) {
	orgID, err := envInt("TOGGL_FOCUS_ORG_ID")
	if err != nil {
		return nil, err
	}
	workspaceID, err := envIntFallback("TOGGL_FOCUS_WORKSPACE_ID", "TOGGL_WORKSPACE_ID")
	if err != nil {
		return nil, err
	}
	projectID, err := envIntFallback("TOGGL_FOCUS_PROJECT_ID", "TOGGL_PROJECT_ID")
	if err != nil {
		return nil, err
	}
	return &Client{
		token:       key,
		workspaceID: workspaceID,
		projectID:   projectID,
		orgID:       orgID,
		focus:       true,
		http:        http.DefaultClient,
	}, nil
}

func envInt(name string) (int64, error) {
	raw := os.Getenv(name)
	if raw == "" {
		return 0, fmt.Errorf("%s is not set", name)
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", name)
	}
	return v, nil
}

// envIntFallback reads primary, or fallback when primary is empty.
func envIntFallback(primary, fallback string) (int64, error) {
	if os.Getenv(primary) != "" {
		return envInt(primary)
	}
	return envInt(fallback)
}

func (c *Client) focusEntriesBetween(ctx context.Context, start, end time.Time) ([]TimeEntry, error) {
	var out []TimeEntry
	for page := 1; page <= focusMaxPages; page++ {
		entries, err := c.focusPage(ctx, start, end, page)
		if err != nil {
			return nil, err
		}
		if len(entries) == 0 {
			return out, nil
		}
		for _, e := range entries {
			// Planned-only blocks have no start; they are not tracked time.
			if e.Start == nil {
				continue
			}
			if e.ProjectID == nil || *e.ProjectID != c.projectID {
				continue
			}
			// A running entry has no duration. Report it as negative so
			// ElapsedSeconds computes the elapsed time from Start.
			duration := int64(-1)
			if e.Duration != nil {
				duration = *e.Duration
			}
			out = append(out, TimeEntry{
				ID:          e.ID,
				Description: e.Description,
				Start:       *e.Start,
				Duration:    duration,
				ProjectID:   e.ProjectID,
				WorkspaceID: e.WorkspaceID,
			})
		}
	}
	return nil, fmt.Errorf("toggl focus: more than %d pages of entries", focusMaxPages)
}

func (c *Client) focusPage(ctx context.Context, start, end time.Time, page int) ([]focusEntry, error) {
	params := url.Values{}
	params.Set("date_from", start.Format(time.RFC3339))
	params.Set("date_to", end.Format(time.RFC3339))
	params.Set("project_id", strconv.FormatInt(c.projectID, 10))
	// Without this, entries that have no task are left out of the list.
	params.Set("include_taskless", "true")
	params.Set("page", strconv.Itoa(page))
	params.Set("per_page", strconv.Itoa(focusPerPage))

	endpoint := fmt.Sprintf("%s/organizations/%d/workspaces/%d/time-entries?%s",
		focusBaseURL, c.orgID, c.workspaceID, params.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, fmt.Errorf("toggl focus auth failed; check TOGGL_FOCUS_API_KEY")
	case resp.StatusCode == http.StatusPaymentRequired:
		return nil, fmt.Errorf("toggl focus quota exceeded (resets in %ss)", resp.Header.Get("X-Toggl-Quota-Resets-In"))
	case resp.StatusCode >= 300:
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("toggl focus %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var body focusPage
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("toggl focus: decode: %w", err)
	}
	return body.Data, nil
}
