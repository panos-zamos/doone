# doone

Do one thing. doone keeps a list of small tasks, and then hides that list while you
work on exactly one of them for 30 or 45 minutes.

## Why

> doone will have cli+web interface, goal is to create a list of small, achievable
> tasks and then focus on one of them and one only with a 30 or 45 minutes timer.
> it should be a remedy to my current work style where I am doing nothing because
> I have so many things to do and can not dedicate to any or I am trying to do many
> at the same time and then none is done completely and I get exhausted

Two failure modes drive this project:

1. The list is long, so no task starts.
2. Several tasks run in parallel, so no task finishes, and the day ends in exhaustion.

A normal task manager makes both worse. It shows the whole backlog all the time, and
the backlog is the source of the paralysis. doone treats the list as a place you
leave. The list exists to produce one decision. After that decision, the list goes
away until the timer ends.

## The loop

1. Write tasks into a flat list. Keep each task small enough for one session.
2. Read the list once and pick one task.
3. Choose 30 or 45 minutes.
4. The list disappears. Only the task and the timer stay on the screen.
5. Work. Pause the timer if you must step away.
6. When the timer ends, mark the task done, or carry it to the next session.

## Two states

| State | What you see | What you decide |
| --- | --- | --- |
| Pick | The whole list | Which single task to start |
| Focus | One task and a timer | Done, or carry over |

The value of doone sits in the second state. Everything the interface shows during a
session must serve the one task on the screen. The list is never ambient during a
session. You can still leave a session to pause, to abandon, or to switch task, but
every exit is a deliberate act.

## Work and personal

doone keeps two lists, `work` and `personal`. One is on screen at a time. The other
stays in the store and out of sight.

A workspace is not a tag, a project or a folder. A task belongs to exactly one of the
two, the two do not nest, and there is no screen that shows both. The split exists for
one reason: what to do next is a different question at your desk and at home, and one
list holding both makes the decision twice as long as either version of it needs to be.

Everything else stays as it was. The lists share one store and one session, so starting
work is still refused while a session runs, whichever list the other task is on. A task
written on the wrong list moves across from the row it sits in.

Two rules keep the split from becoming a hiding place:

1. There is no view of both lists at once. A combined list is the disease.
2. The pick screen never says how many tasks the other list holds. A count is not a
   list, but it is list pressure, and the pick screen carries one decision.

The cost is real and you should know it. A workspace is a curtain, not a subtraction.
Forty tasks split two ways are still forty tasks. Only finishing them, or dropping them,
makes the number smaller.

## Scope of the first version

- A single local store. One file on your machine. No accounts, no server, no sync.
- Two flat lists, work and personal. Inside a list there are no projects, no tags, no
  priorities, no due dates and no cap on length.
- Three session lengths: 15, 30 and 45 minutes.
- One core with two front ends. The CLI and the web UI read and write the same store.
- The web UI runs on your own machine.

Out of scope for now: sync between devices, shared lists, streaks, charts, reports,
board views, and a mobile app.

## Install and run

```
go build -o doone .
./doone web --open
```

doone listens on `127.0.0.1:7373` and never on a public address. Your list is one
person's business, so it does not go on the network.

The store is a single JSON file. `DOONE_STORE` or `--store` sets the path. Without
either, doone uses `$XDG_DATA_HOME/doone/store.json`, and falls back to
`~/.local/share/doone/store.json`.

Do not run a second copy against a second store to keep work and personal apart. Each
store carries a session of its own, so two copies let two sessions run at once. That is
the failure doone exists to prevent, and it is why the two lists live in one file.

A store written before the two lists existed opens without a migration step. Every task
in it arrives on the work list, and you move the personal ones across from their rows.

The step goes one way. doone refuses a store written by a later version of itself, so
once this build has written your file, a build without the two lists cannot open it. Copy
the store first if you expect to go back.

## Letting an agent add tasks

doone takes tasks over HTTP, so an agent can put work on the list for you.
[AGENTS.md](AGENTS.md) is written to be handed to one. Most of it is about what to add
rather than how, because the failure an agent brings to a focus tool is a long list.

## How the timer works

doone records when a session started and when it was paused. It computes the time
that remains each time you ask. It never counts a number down.

This is what makes a session survive real life. Close the tab for twenty minutes and
come back: the session has ended, and doone offers you the choice between done and
carried. Pause it and go home: the session loses nothing, because a pause that is
still open keeps growing.

## How the end reaches you

A timer you do not notice is a timer that did not work. doone marks the end four
ways, so the moment survives a second screen and a task you are deep inside.

1. A chime, three times over — at the end, and again after thirty and sixty
   seconds. One softer note sounds when a session starts. That note tells you the
   sound is on, and gives you the chance to turn it off before the evening.
2. The window title carries the clock, so a covered window still reports the time
   from the task bar.
3. The whole screen takes a wash of the accent colour. The corner of your eye
   catches it before you read a word.
4. A quiet counter runs forward past the end, so a session you come back to late
   tells you how late.

`Sound on` and `Sound off` sit beside the theme switch on the pick screen. The
choice stays in the browser and never reaches the store.

The chime is scheduled against the audio clock at the moment the session starts,
rather than fired by a page timer. A minimised window has its timers slowed to one
a minute. The audio clock ignores that, so the chime arrives on time.

## Status

The core and the web UI work. Both screens are built, in light and dark, at desktop
and phone widths.

The task commands for the CLI are not built yet. `doone web` is the only command.

The store holds more than the interface shows. Every finished session is kept, with
its pause intervals, how it ended and which list it belonged to, and each task counts
how often it carried over. Nothing reads that yet. It is recorded now so the questions
below stay answerable later without a change to the store format.

## Open questions

1. A session can pause. How long can a pause run before the session counts as a break?
   **Still open.** doone records each pause interval, so the question can be answered
   from real data rather than a guess.
2. A session can switch to another task. Should doone record the switch, so the
   pattern becomes visible later? **Answered: yes.** A switch and an abandon do the
   same thing to the task, but they are stored as different outcomes.
3. A task can carry over. After several carry-overs, should doone ask you to split
   the task or drop it? **Still open.** doone counts the carry-overs and shows a badge
   after the first one. It does not yet say anything about the count.
4. Does the CLI hold the terminal for the whole session, or run the timer in the
   background? **Still open**, and now easier. Session state lives in the store and
   the time is computed, not counted, so either answer works without a change to the
   core.
5. The two lists hide each other. What stops the hidden one growing? **Still open.** The
   answer has to be the weekly review, which must count both lists and report one total.
   Until that exists, doone can make a backlog easier to ignore than it was before.

## Licence

MIT. See [LICENSE](LICENSE).
