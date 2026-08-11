# Design prompt — doone web UI

Copy the fenced block below into a fresh Claude conversation. The text stands alone,
so it needs no other file from this repository.

```text
Design the web UI for doone, a single-user focus tool. Its purpose is to stop the
user from working on many tasks at once. The user opens it, picks one small task,
and works on that task alone for 30 or 45 minutes.

The app has two states and nothing else.

Pick. A plain list of small tasks. The user adds a task, reads the list once, and
chooses one task. The choice starts a session of 30 or 45 minutes. Make this screen
calm and deliberate. It is a decision point, not a dashboard.

Focus. One task fills the screen. A large task title and a timer. This is the hard
requirement: the list is never ambient here. Do not display it, do not summarise it,
and do not let the user glance at it. No task counts, no progress bars over the
backlog, no peek, no sidebar, no navigation bar. The anti-pattern to avoid is a task
list sitting beside a running timer. That layout defeats the whole app.

The user can still leave focus, but only on purpose. An exit is quiet, secondary, and
costs a confirmation, so no accidental tap returns the user to the list. There are
two exits: abandon the session, or switch to another task.

Focus also carries pause and resume, and an end-of-session choice between "done" and
"carry to the next session".

Do not design any of these: a kanban board, a dashboard, streaks, charts, analytics,
progress rings, gamification, notification chrome, or a settings drawer.

Tone: calm and low stimulation. The user's failure mode is exhaustion, so the
interface must remove stimulation rather than add it. Few colours, one accent at
most, generous whitespace, and large type on the single task.

Deliver both states at desktop and mobile widths, in light and dark, and show the
transition from pick to focus.
```
