# Adding tasks to doone from an agent

This file tells an agent how to put tasks on a doone list. Read all of it before you
write the first task. The rules about **what** to add matter more than the mechanics of
adding it.

## What doone is, and why it constrains you

doone exists to stop one person working on many things at once. The user reads the list
once, picks a single task, and works on that task alone for 15, 30 or 45 minutes. The
list then disappears until the session ends.

Two failure modes drive the whole design:

1. The list is long, so no task starts.
2. Several tasks run at once, so no task finishes, and the day ends in exhaustion.

An agent that adds twenty tasks recreates the first failure mode. A long list is not a
richer list — it is the disease. Read the section on how many to add and take it
seriously.

## Before you start

doone must be running. It listens on the loopback address only.

```
doone web
```

The default address is `http://127.0.0.1:7373`. Check it before you do anything else:

```
curl -sf http://127.0.0.1:7373/api/state
```

No answer means doone is not running. Say so and stop. Do not start it yourself unless
the user asked you to.

## Read the list first

```
curl -s http://127.0.0.1:7373/api/state
```

```json
{
  "phase": "pick",
  "tasks": [
    { "id": "15d9adb13618", "text": "Reply to Mira with the revised dates", "carried": false }
  ],
  "lengths": [15, 30, 45],
  "workspace": "work",
  "workspaces": ["work", "personal"]
}
```

Read it to avoid adding something that is already there. doone accepts duplicate text
without complaint, so it will not stop you.

**`phase` tells you whether the user is working.** It is `pick` when the list is on
screen, and `running`, `paused` or `ending` during a session. In those three phases
`tasks` is always empty, because doone does not send the list to a running session. That
is deliberate and it is the point of the application. Do not treat the empty array as an
error, and do not look for another way to read the list.

**`workspace` is the list on screen, and `tasks` holds that list only.** doone keeps two,
`work` and `personal`. The other one is never sent, in any phase. You therefore cannot
read the whole store, and you must not try. Both fields are absent during a session, for
the same reason `tasks` is empty.

## Add a task

```
curl -s -X POST http://127.0.0.1:7373/api/tasks \
  -H 'Content-Type: application/json' \
  -d '{"text": "Reply to Mira with the revised dates"}'
```

`text` is the only field you must send. `workspace` is the one you may add, and it takes
`work` or `personal`. Any other field gives 400.

**Name the workspace when you know it.** Work tasks on the personal list are the way an
agent makes doone worse: the user does not see them at the desk, and meets them in the
evening. If the user's request does not say which list, and the material does not make it
plain, ask rather than guess.

Leaving `workspace` out puts the task on the list the user is looking at now. That is a
safe default, not a good one — it depends on which list happened to be on screen.

**A task added during a session is saved, but the reply will show `"tasks": []`.** The
reply describes the session on screen, not the list. Do not read that as a failure and
do not send it again. Wait until `phase` is `pick` if you want to confirm.

## What makes a good task

One test decides it: **can the user finish this in one session and say "done"?**

| Good | Poor | Why |
| --- | --- | --- |
| Reply to Mira with the revised dates | Sort out the Mira situation | The first one ends. The second has no edge. |
| Cut slide 4 down to one sentence | Improve the deck | You cannot finish "improve". |
| Write the two paragraphs about pricing | Write the pricing page | Too big for one session. |
| Read the lease clause on notice periods | Deal with the flat | This is a project, not a task. |

Rules that follow from that test:

1. **One verb, one object.** If a task needs the word "and", it is two tasks, or it is
   too big.
2. **It must fit in 45 minutes.** If it does not, split it into the first real step, or
   leave it out and tell the user it needs breaking down.
3. **It must have an end the user can see.** "Work on X" and "think about Y" fail here.
4. **Write it so it makes sense cold.** The user reads this at 9am with no memory of
   your reasoning. Include the name, the file, the number.
5. **Keep it flat.** A list has no projects, tags, priorities or due dates. Do not encode
   them in the text with prefixes such as `[urgent]` or `P1:`. The user picks by
   reading, not by sorting. The two workspaces are the only division doone has, and they
   are named in the request rather than written into the text.

## How many to add

**Add the fewest tasks that are true.** Three is usually right. Seven is usually too
many.

If your source material yields twenty candidates, do not add twenty. Add the two or
three the user can actually do next, and tell them in your reply what you held back and
why. The held-back list belongs in your message, not on the doone list.

If you cannot tell which few matter, ask. A question costs less than a list the user
cannot face.

## What you must not do

1. **Do not start a session.** `POST /api/session/start` exists, but choosing the one
   task is the user's decision and it is the only decision doone asks of them. Taking it
   away removes the point of the tool.
2. **Do not pause, resume, abandon or end a session.** If a session is running, the user
   is working. Leave them alone.
3. **Do not mark a task done.** You did not do it.
4. **Do not try to see the list during a session.** There is no supported route, and
   reading the store file behind doone's back defeats the one rule the application
   enforces.
5. **Do not add a backlog, a someday list, or anything you are not sure about.**
6. **Do not switch the workspace, and do not move a task between workspaces.** Both
   routes exist for the person, not for you. Switching the list changes what is on
   screen, and a switch you did not ask for is as disruptive as starting a session.

Adding tasks is the whole of your remit.

## Answers you may get

| Status | Meaning | What to do |
| --- | --- | --- |
| 200 | The task was added | Nothing. `tasks` is empty if a session is running. |
| 400 | Empty text, an unknown workspace, or a field doone does not take | Fix the request. Do not repeat it unchanged. |
| 405 | Wrong method | `POST` to `/api/tasks`, not `GET`. |
| 409 | A session rule was broken | You should not be hitting this. Re-read the previous section. |
| 500 | doone could not read or write its store | Stop and tell the user. Do not retry in a loop. |

Errors arrive as `{"error": "..."}`. The message is meant for a person, so pass it on
rather than paraphrasing it.

## A worked example

The user says: "I have notes from the Mira call, put what I need to do into doone."

```
# 1. Is doone running, and is the user in a session?
curl -s http://127.0.0.1:7373/api/state

# 2. The notes yield six candidates. Two matter this week, and a call about
#    work belongs on the work list whichever list is on screen.
curl -s -X POST http://127.0.0.1:7373/api/tasks \
  -H 'Content-Type: application/json' \
  -d '{"text": "Reply to Mira with the revised dates", "workspace": "work"}'

curl -s -X POST http://127.0.0.1:7373/api/tasks \
  -H 'Content-Type: application/json' \
  -d '{"text": "Cut the pricing section of the deck to one slide", "workspace": "work"}'
```

Then tell the user plainly: two tasks added, and here are the four you left off and the
reason. That reply is where the other four belong.

---

## Working on doone itself

This file covers using doone. If you are changing its code, the conventions are:

- Stdlib only. There is no `go.sum`, and adding a dependency needs a reason.
- `make check` runs `gofmt`, `go vet` and the tests under `-race`.
- Session timing is derived from timestamps and never counted down. Any change that
  stores a remaining-time value is wrong.
- `newView` in `internal/web/view.go` withholds the task list outside the pick phase, and
  the workspaces with it. `TestFocusNeverCarriesTheList` guards both. Do not weaken it.
- The two workspaces share one `State`, and therefore one active session. Anything that
  gives a workspace a session, a store file or a process of its own is wrong.
- The pick screen is never told how many tasks the other workspace holds. The guard test
  reads task text, so it would not catch a count. Add the assertion if you add a field.
- The end chime is scheduled against the audio clock when the session starts. Do not
  replace it with a page timer. A minimised window has its timers slowed to one a
  minute, and the chime would arrive that late.
- Nothing in the browser counts the overtime either. It comes from `elapsed_ms`, which
  the server lets grow past the session length.
