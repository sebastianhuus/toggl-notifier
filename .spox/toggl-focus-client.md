status: ongoing
date: 2026-12-09
tagline: Read time entries from the new Toggl (Focus API) so daily/weekly checks see them

# Toggl Focus client

## Intent
Toggl has moved to a new unified product (app.toggl.com) whose time entries only reach Toggl Track through an optional live sync. `togglclient` reads the Track API, so entries logged in the new Toggl can be missing from `check`, `weekly` and `remind_start`. Add support for the new Toggl public API (Focus API), selected by a new env var, so the notifier counts time from the new product while keeping Track as the fallback.

## Acceptance criteria
- [x] With `TOGGL_FOCUS_API_KEY` unset, `check`, `weekly`, `remind_start` and `api/toggl` behave exactly as before (Track API).
- [ ] With `TOGGL_FOCUS_API_KEY` set, `GET /api/check?dry_run=1&day=YYYY-MM-DD` counts an entry that was logged only in the new Toggl.
- [ ] Planned / calendar-only blocks from the new Toggl are not counted as tracked time.
- [x] `.env.example` and `readme.md` document the new variable(s).

## Non-goals
- Removing the Track client or the unused `toggl/` package.
- Importing or back-filling history between the two products.
- Changing the compare/threshold logic or the Google Calendar side.

## Open questions
- Should the Focus client replace `togglclient` entirely once verified? Recommend: keep the env-var switch until it has run cleanly for a couple of weeks, then drop the Track path.

## Notes
Decided: auth is `Authorization: Bearer <key>` (verified with `GET /api/organizations`).
Decided: new vars are `TOGGL_FOCUS_API_KEY` (selects the backend), `TOGGL_FOCUS_ORG_ID` (required with it), and optional `TOGGL_FOCUS_WORKSPACE_ID` / `TOGGL_FOCUS_PROJECT_ID` that fall back to the Track vars. Implemented in `togglclient/focus.go`.
Decided: workspace IDs are the same in both products, project IDs differ. The Track project maps to Focus project `LTS` (id 5797574); confirmed by identical totals on 2026-12-03 (510 min). `TOGGL_FOCUS_PROJECT_ID` is therefore required in practice.
Verified locally 2026-12-09 with a throwaway probe over `EntriesForDay`: Focus returned 510 min on 12-03 (same as Track) plus 210 / 90 / 330 min on 12-04 / 12-08 / 12-09, which Track did not have. No planned-only entries existed in that range, so the planned-block filter is untested against live data. The full `check` handler could not run locally: the stored Google refresh token is rejected by the local OAuth client (see memory: shared Google token).
Implementation note: the list call must pass `include_taskless=true`, otherwise entries without a task are omitted by default.
Decided: the new variable selects the backend; unset means Track, so the switch is reversible without a deploy of code.
Decided: spec first, then implement. Quick no-code alternative, if wanted meanwhile: enable live sync (Admin settings → Connections → Toggl Track sync, direction Two-way or Toggl → Track). It only copies entries completed or edited after it is turned on.

Focus API facts from the docs (not yet verified against a live account):
- Base `https://focus.toggl.com/api`; list `GET /organizations/{org}/workspaces/{ws}/time-entries` with required `date_from` / `date_to` (RFC 3339, percent-encode `+`). Returns only the caller's own entries, overlapping the range.
- Paged: `page` from 1, `per_page` max 100, response `{data, page, per_page}`, no total; keep fetching until an empty page.
- Entry fields: `id`, `start`, `duration` (seconds), `project_id`, `workspace_id`, `planned_start`, `planned_duration`, `calendar_event_id`. No `stop`.
- A running entry has `start` but no `duration`, so elapsed time must be computed from `start`, replacing the negative-duration handling in `togglclient`. A running timer is returned only if it started inside the range.
- Planned-only entries have `planned_*` and no `start`/`duration`; there is no explicit planned flag, so filter on missing `start`.
- Quota: 30 requests/hour (Free), 240 (Starter), 600 (Premium) per user per org; over quota returns HTTP 402. Daily `check` plus `weekly` is well below this.

Code touchpoints: `togglclient/client.go` (`New`, `entriesBetween`, `ElapsedSeconds`), consumed by `api/check`, `api/weekly`, `api/remind_start`, `api/toggl`. Keep the exported `TimeEntry` / `TotalSeconds` shape so handlers don't change.
