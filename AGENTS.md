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
  "lengths": [15, 30, 45]
}
```

Read it to avoid adding something that is already there. doone accepts duplicate text
without complaint, so it will not stop you.

**`phase` tells you whether the user is working.** It is `pick` when the list is on
screen, and `running`, `paused` or `ending` during a session. In those three phases
`tasks` is always empty, because doone does not send the list to a running session. That
is deliberate and it is the point of the application. Do not treat the empty array as an
error, and do not look for another way to read the list.

## Add a task

```
curl -s -X POST http://127.0.0.1:7373/api/tasks \
  -H 'Content-Type: application/json' \
  -d '{"text": "Reply to Mira with the revised dates"}'
```

`text` is the only field. Anything else gives 400.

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
5. **Keep it flat.** doone has no projects, tags, priorities or due dates. Do not encode
   them in the text with prefixes such as `[urgent]` or `P1:`. The user picks by
   reading, not by sorting.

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

Adding tasks is the whole of your remit.

## Answers you may get

| Status | Meaning | What to do |
| --- | --- | --- |
| 200 | The task was added | Nothing. `tasks` is empty if a session is running. |
| 400 | Empty text, or a field other than `text` | Fix the request. Do not repeat it unchanged. |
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

# 2. The notes yield six candidates. Two matter this week.
curl -s -X POST http://127.0.0.1:7373/api/tasks \
  -H 'Content-Type: application/json' \
  -d '{"text": "Reply to Mira with the revised dates"}'

curl -s -X POST http://127.0.0.1:7373/api/tasks \
  -H 'Content-Type: application/json' \
  -d '{"text": "Cut the pricing section of the deck to one slide"}'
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
- `newView` in `internal/web/view.go` withholds the task list outside the pick phase.
  `TestFocusNeverCarriesTheList` guards it. Do not weaken either.
- The end chime is scheduled against the audio clock when the session starts. Do not
  replace it with a page timer. A minimised window has its timers slowed to one a
  minute, and the chime would arrive that late.
- Nothing in the browser counts the overtime either. It comes from `elapsed_ms`, which
  the server lets grow past the session length.
