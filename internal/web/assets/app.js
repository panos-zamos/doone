// doone — the browser half.
//
// Two rules shape this file.
//
// The server is the authority on time. This script never counts a timer down.
// It anchors to the remaining time the server reported, together with the
// instant it arrived, and derives the display from elapsed real time. A slow
// frame, a background tab or a sleeping machine therefore cannot make the
// browser and the store disagree.
//
// The list belongs to the pick screen. The server sends no tasks during a
// session, so there is nothing here to show even by accident.
//
// The same rule governs the chime. It is not fired by a page timer, because a
// window that is minimised or on another desktop has its timers throttled to
// once a minute. It is scheduled against the audio clock instead, which runs on
// the sound hardware and ignores that throttling.

const $ = (id) => document.getElementById(id);

const app = $('app');
const screenPick = $('screen-pick');
const screenFocus = $('screen-focus');
const list = $('list');
const empty = $('empty');
const draft = $('draft');
const spaces = $('spaces');
const noteEl = $('note');
const themeBtn = $('theme');
const soundBtn = $('sound');
const focusTitle = $('focus-title');
const focusRunning = $('focus-running');
const focusEnding = $('focus-ending');
const meterFill = $('meter-fill');
const timeLabel = $('time-label');
const endingLine = $('ending-line');
const overtimeEl = $('overtime');
const pauseBtn = $('pause');
const leaveBtn = $('leave');
const veil = $('veil');
const keepGoing = $('keep-going');
const alertEl = $('alert');

// How long the cross-fade takes to hand one screen to the other. It matches
// the transition in app.css.
const HANDOVER = 440;
const TICK = 250;

// The end chime sounds three times in all — at the end, and twice more at half
// a minute apart. One chime is exactly what a person deep in a task misses.
// Three is enough to be caught and few enough to stop nagging.
const CHIME_TIMES = 3;
const CHIME_GAP = 30;

// What the pick screen says after a session ends. These live here because they
// are presentation, not something the store should carry.
const NOTES = {
  done: '',
  carry: 'Carried over. Give it one more session.',
  abandon: 'Session abandoned. The task is still there.',
  switch: 'Choose the one task you are switching to.',
};

let view = null;
let anchor = null;
let note = '';
let confirmOpen = false;
let handoverTimer = null;
let alertTimer = null;
// When the local countdown reaches zero, the browser asks the server to
// confirm. This holds the time of the last such question, so a server that has
// not caught up yet — or a request that failed — is retried at a calm pace
// rather than every quarter second.
let lastExpiryCheck = 0;
const EXPIRY_RECHECK = 2000;

/* ---- talking to doone --------------------------------------------------- */

async function api(path, body) {
  const options = body === undefined
    ? { headers: { Accept: 'application/json' } }
    : {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
        body: JSON.stringify(body),
      };
  const response = await fetch(path, options);
  let data = {};
  try {
    data = await response.json();
  } catch {
    // An empty or unreadable body falls through to the status check.
  }
  if (!response.ok) {
    throw new Error(data.error || 'doone could not complete that.');
  }
  return data;
}

// send returns the new view, or null when something went wrong. Every caller
// checks, so one failed request never leaves the screen in a half-changed state.
async function send(path, body) {
  try {
    return await api(path, body);
  } catch (err) {
    showAlert(err.message);
    // Whatever the server thinks now is more trustworthy than what is on
    // screen, so pull the truth back in.
    if (path !== '/api/state') refresh();
    return null;
  }
}

async function refresh() {
  try {
    apply(await api('/api/state'));
  } catch {
    // A failed refresh leaves the last good view in place rather than
    // blanking the screen.
  }
}

/* ---- phases ------------------------------------------------------------- */

// goto puts a phase on screen at once.
function goto(phase) {
  clearTimeout(handoverTimer);
  app.dataset.phase = phase;
  screenPick.classList.toggle('is-on', phase === 'pick');
  screenFocus.classList.toggle('is-on', phase !== 'pick');
}

// handover fades both screens out, then brings the new one in. "entering" and
// "leaving" exist only for this, which is why the server never hears of them.
function handover(phase) {
  clearTimeout(handoverTimer);
  app.dataset.phase = phase === 'pick' ? 'leaving' : 'entering';
  screenPick.classList.remove('is-on');
  screenFocus.classList.remove('is-on');
  handoverTimer = setTimeout(() => goto(phase), HANDOVER);
}

function apply(next) {
  view = next;
  setAnchor(next.session);
  syncChimes(next);
  goto(next.phase);
  render();
}

/* ---- time --------------------------------------------------------------- */

function setAnchor(session) {
  anchor = session
    ? {
        remaining: session.remaining_ms,
        elapsed: session.elapsed_ms,
        total: session.total_ms,
        paused: session.paused,
        at: performance.now(),
      }
    : null;
}

// remainingNow derives the display from the anchor. A paused session holds
// still, because the server stopped counting for it too.
function remainingNow() {
  if (!anchor) return 0;
  if (anchor.paused) return anchor.remaining;
  return Math.max(0, anchor.remaining - (performance.now() - anchor.at));
}

// The remaining time stops at zero, but the elapsed time does not — the server
// keeps it growing past the session length. The overrun is therefore already in
// every payload and needs no new field.
function elapsedNow() {
  if (!anchor) return 0;
  if (anchor.paused) return anchor.elapsed;
  return anchor.elapsed + (performance.now() - anchor.at);
}

function overtimeNow() {
  if (!anchor) return 0;
  return Math.max(0, elapsedNow() - anchor.total);
}

function clock(ms) {
  const total = Math.max(0, Math.ceil(ms / 1000));
  const minutes = String(Math.floor(total / 60)).padStart(2, '0');
  const seconds = String(total % 60).padStart(2, '0');
  return `${minutes}:${seconds}`;
}

function paintTime() {
  if (!anchor) return;
  const left = remainingNow();
  const done = ((anchor.total - left) / Math.max(1, anchor.total)) * 100;
  meterFill.style.width = `${Math.min(100, Math.max(0, done))}%`;
  timeLabel.textContent = anchor.paused
    ? `Paused · ${clock(left)} left`
    : `${clock(left)} left`;
  overtimeEl.textContent = `${clock(overtimeNow())} over`;
  paintTitle();
}

// The window title is the only part of doone a covered window still shows. It
// carries the clock to the task bar, so the state is readable without the
// window being on top of anything.
//
// The overrun goes here too. The counter on the screen answers "by how much",
// but it answers it on the screen you are not looking at, which is the whole
// problem. The title is the one channel that reaches you anyway.
let lastTitle = '';
function paintTitle() {
  let next = 'doone';
  if (view && view.session) {
    if (view.phase === 'ending') {
      const over = overtimeNow();
      next = over < 1000 ? 'Time is up · doone' : `${clock(over)} over · doone`;
    } else if (anchor && anchor.paused) next = `Paused ${clock(remainingNow())} · doone`;
    else next = `${clock(remainingNow())} · doone`;
  }
  if (next === lastTitle) return;
  document.title = next;
  lastTitle = next;
}

function tick() {
  if (!view || !view.session) return;
  paintTime();

  // The countdown reaching zero is a prompt to ask the server, never a reason
  // to change the screen on our own. The two clocks can disagree by a little,
  // so the question may need asking more than once — but slowly, and only
  // until the server agrees the session is over.
  if (anchor.paused || view.phase === 'ending' || remainingNow() > 0) return;
  const since = performance.now() - lastExpiryCheck;
  if (since >= EXPIRY_RECHECK) {
    lastExpiryCheck = performance.now();
    refresh();
  }
}

/* ---- drawing ------------------------------------------------------------ */

function render() {
  if (!view) return;

  noteEl.textContent = note;
  themeBtn.textContent = theme() === 'dark' ? 'Light' : 'Dark';
  paintSound();
  paintTitle();

  if (view.phase === 'pick') {
    renderSpaces();
    renderList(view.tasks || []);
  }

  if (view.session) {
    focusTitle.textContent = view.session.task_text;
    const ending = view.phase === 'ending';
    focusRunning.hidden = ending;
    focusEnding.hidden = !ending;
    pauseBtn.textContent = view.session.paused ? 'Resume' : 'Pause';
    endingLine.textContent = `${view.session.minutes} minutes are up.`;
    paintTime();
  }

  veil.hidden = !confirmOpen;
}

// The server names the lists and says which one is live. The switcher is drawn
// from that, so the browser holds no opinion about how many lists there are.
function renderSpaces() {
  spaces.replaceChildren();
  for (const name of view.workspaces || []) {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = 'space';
    button.textContent = name;
    button.setAttribute('aria-current', String(name === view.workspace));
    button.addEventListener('click', () => switchWorkspace(name));
    spaces.append(button);
  }
  // Saying which list you are adding to, at the point of typing, is what stops
  // a work task landing in the evening list. The empty message names it too:
  // "nothing on the list" is a different sentence when the other list is full.
  draft.placeholder = view.workspace
    ? `Add one small task to ${view.workspace}`
    : 'Add one small task';
  empty.textContent = view.workspace
    ? `Nothing on the ${view.workspace} list. Write one small thing below.`
    : 'Nothing on the list. Write one small thing below.';
}

// otherSpace is where the move button sends a task. doone keeps two lists, so
// "the other one" is unambiguous and needs no menu.
function otherSpace() {
  return (view.workspaces || []).find((name) => name !== view.workspace) || '';
}

function renderList(tasks) {
  list.replaceChildren();
  empty.hidden = tasks.length > 0;

  for (const task of tasks) {
    const row = document.createElement('div');
    row.className = 'row';

    const text = document.createElement('p');
    text.className = 'row__text';
    // textContent, not innerHTML. A task is text the user typed, and it stays
    // text.
    text.textContent = task.text;
    row.append(text);

    if (task.carried) {
      const badge = document.createElement('span');
      badge.className = 'row__carried';
      badge.textContent = 'carried';
      row.append(badge);
    }

    const other = otherSpace();
    if (other) {
      const move = document.createElement('button');
      move.type = 'button';
      move.className = 'row__move';
      move.textContent = `→ ${other}`;
      move.setAttribute('aria-label', `Move "${task.text}" to ${other}`);
      move.addEventListener('click', () => moveTask(task.id, other));
      row.append(move);
    }

    const durations = document.createElement('div');
    durations.className = 'row__durations';
    for (const minutes of view.lengths) {
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'duration';
      button.textContent = String(minutes);
      button.setAttribute('aria-label', `Work on "${task.text}" for ${minutes} minutes`);
      button.addEventListener('click', () => start(task.id, minutes));
      durations.append(button);
    }
    const unit = document.createElement('span');
    unit.className = 'row__unit';
    unit.textContent = 'min';
    durations.append(unit);

    row.append(durations);
    list.append(row);
  }
}

function showAlert(message) {
  alertEl.textContent = message;
  alertEl.hidden = false;
  clearTimeout(alertTimer);
  alertTimer = setTimeout(() => {
    alertEl.hidden = true;
  }, 5000);
}

/* ---- what the user does ------------------------------------------------- */

async function addTask() {
  const text = draft.value.trim();
  if (!text) return;
  // The list on screen is named, rather than left to the server to assume. A
  // second tab may have switched the live list since this page last looked, and
  // the task belongs where the person typing it can see it.
  const next = await send('/api/tasks', { text, workspace: view?.workspace });
  if (!next) return;
  draft.value = '';
  apply(next);
  draft.focus();
}

async function switchWorkspace(name) {
  if (!view || name === view.workspace) return;
  const next = await send('/api/workspace', { workspace: name });
  if (next) {
    note = '';
    apply(next);
  }
}

async function moveTask(id, workspace) {
  // The row is about to leave, and with it the button that was focused. Keeping
  // the place in the list rather than dropping to the top of the page is what a
  // keyboard needs to move a second task without starting over.
  const place = [...list.querySelectorAll('.row')].findIndex((row) => row.contains(document.activeElement));
  const next = await send(`/api/tasks/${encodeURIComponent(id)}/workspace`, { workspace });
  if (!next) return;
  apply(next);
  if (place < 0) return;
  const rows = list.querySelectorAll('.row__move');
  const landing = rows[Math.min(place, rows.length - 1)];
  if (landing) landing.focus();
  else draft.focus();
}

async function start(taskID, minutes) {
  // Open the audio inside the click, before anything is awaited. This is the
  // gesture the browser needs, and it is the only one a session is guaranteed
  // to get.
  openAudio();
  const next = await send('/api/session/start', { task_id: taskID, minutes });
  if (!next) return;
  note = '';
  view = next;
  setAnchor(next.session);
  syncChimes(next);
  chimeStart();
  render();
  handover(next.phase);
}

async function togglePause() {
  if (!view || !view.session) return;
  const next = await send('/api/session/pause', { paused: !view.session.paused });
  if (next) apply(next);
}

async function end(outcome) {
  const next = await send('/api/session/end', { outcome });
  if (!next) return;
  confirmOpen = false;
  note = NOTES[outcome] ?? '';
  view = next;
  setAnchor(null);
  syncChimes(next);
  render();
  handover('pick');
}

function openConfirm() {
  confirmOpen = true;
  veil.hidden = false;
  keepGoing.focus();
}

function closeConfirm() {
  confirmOpen = false;
  veil.hidden = true;
  leaveBtn.focus();
}

/* ---- sound -------------------------------------------------------------- */

// The chimes are made here rather than fetched. Two oscillators cost nothing to
// ship, and doone stays a binary with no assets it did not write.
//
// A browser refuses to play sound until the person has touched the page. The
// click that starts a session is that touch, which is why the start chime is
// not only a courtesy: it opens the audio for the chime that matters, three
// quarters of an hour later.

const SOUND_KEY = 'doone.sound';

// The chime, gathered in one place so it can be tuned without reading the code
// around it. Peaks are gain, from 0 to 1. `.panos/chime.html` plays these
// numbers in a browser and prints this block back with whatever you settle on.
const CHIME = {
  wave: 'sine',
  startHz: 587.33,
  startSeconds: 0.52,
  startPeak: 0.27,
  lowHz: 659.25,
  highHz: 987.77,
  apart: 0.17,
  lowSeconds: 0.3,
  highSeconds: 0.42,
  endPeak: 0.27,
};

let soundOn = storedSound();
let audio = null;
// Everything scheduled hangs off this one node, so silencing the lot is a
// single disconnect that cannot half-fail.
let bus = null;
// Every cancellation moves this on. A schedule that was waiting for the audio
// to open checks it before laying anything down, so a pause or a departure that
// happened during the wait is not overwritten by a stale plan.
let generation = 0;

function storedSound() {
  try {
    return localStorage.getItem(SOUND_KEY) !== 'off';
  } catch {
    return true; // private browsing, or storage turned off
  }
}

// openAudio resolves once the clock is actually running. resume() has to be
// called from inside a gesture, but waiting for it afterwards is allowed.
//
// The wait is the point. A suspended context has a clock stopped at zero, so
// anything scheduled against it lands at the wrong moment — and a page that
// loads straight into a running session, after a reload or a restart, has had
// no gesture yet. Scheduling is therefore held until the first touch.
function openAudio() {
  if (!soundOn) return Promise.resolve(null);
  if (!audio) {
    const Ctor = window.AudioContext || window.webkitAudioContext;
    if (!Ctor) return Promise.resolve(null);
    audio = new Ctor();
    bus = audio.createGain();
    bus.connect(audio.destination);
  }
  if (audio.state === 'running') return Promise.resolve(audio);
  // A resume that settles is not proof the clock runs. It can resolve and leave
  // the context asleep when the machine has no sound output, so the state is
  // read again rather than assumed.
  return Promise.resolve(audio.resume()).then(
    () => (audio.state === 'running' ? audio : null),
    () => null,
  );
}

function cancelChimes() {
  generation++;
  if (!audio) return;
  try {
    bus.disconnect();
  } catch {
    // Already gone. A fresh bus below is all that matters.
  }
  bus = audio.createGain();
  bus.connect(audio.destination);
}

// tone schedules one note. The envelope ramps rather than switches, because a
// square edge on a sine wave clicks.
function tone(at, hz, seconds, peak) {
  const osc = audio.createOscillator();
  const gain = audio.createGain();
  osc.type = CHIME.wave;
  osc.frequency.value = hz;
  gain.gain.setValueAtTime(0.0001, at);
  gain.gain.exponentialRampToValueAtTime(peak, at + 0.03);
  gain.gain.exponentialRampToValueAtTime(0.0001, at + seconds);
  osc.connect(gain).connect(bus);
  osc.start(at);
  osc.stop(at + seconds + 0.05);
}

// One soft note. Quiet enough to be a confirmation rather than an event.
async function chimeStart() {
  const ctx = await openAudio();
  if (!ctx || !soundOn) return;
  tone(ctx.currentTime + 0.02, CHIME.startHz, CHIME.startSeconds, CHIME.startPeak);
}

// A rising fifth, three times over a minute. It is laid down in one go, so a
// throttled or frozen page cannot delay it.
async function scheduleEnd(remainingMS) {
  const mine = generation;
  const ctx = await openAudio();
  if (!ctx || mine !== generation) return;
  const first = ctx.currentTime + Math.max(0, remainingMS) / 1000;
  for (let i = 0; i < CHIME_TIMES; i++) {
    const at = first + i * CHIME_GAP;
    tone(at, CHIME.lowHz, CHIME.lowSeconds, CHIME.endPeak);
    tone(at + CHIME.apart, CHIME.highHz, CHIME.highSeconds, CHIME.endPeak);
  }
}

// syncChimes derives the schedule from the same view the screen is drawn from,
// so every refresh corrects it. That matters after the machine sleeps: the
// audio clock sleeps too, and the next refresh puts the chime back where the
// server says it belongs.
function syncChimes(next) {
  const session = next.session;
  if (!session) {
    cancelChimes();
    return;
  }
  // Once the time is up the chimes are already scheduled and one may be
  // sounding. Rescheduling here would cut it off and start it again, which is
  // what the expiry re-check would otherwise do every two seconds.
  if (session.remaining_ms <= 0) return;
  cancelChimes();
  if (session.paused) return;
  scheduleEnd(session.remaining_ms);
}

// A reload during a session leaves the audio shut, because a clock can only
// start after the person has touched the page. The first touch of any kind
// opens it and puts the chime back. The test is whether the clock runs, not
// whether a context exists — a context made before any gesture exists but is
// asleep, and treating that as done is how the chime goes missing.
function unlock() {
  if (!soundOn || (audio && audio.state === 'running')) return;
  openAudio().then((ctx) => {
    if (ctx && view) syncChimes(view);
  });
}

function paintSound() {
  soundBtn.textContent = soundOn ? 'Sound on' : 'Sound off';
  soundBtn.setAttribute('aria-pressed', String(soundOn));
}

function toggleSound() {
  soundOn = !soundOn;
  try {
    localStorage.setItem(SOUND_KEY, soundOn ? 'on' : 'off');
  } catch {
    // Without storage the choice lasts for this page only, which is still
    // better than refusing to switch.
  }
  // This click is itself a gesture, so turning sound on here is enough to open
  // the audio for the session that follows.
  if (soundOn) openAudio();
  else cancelChimes();
  paintSound();
  if (view) syncChimes(view);
}

/* ---- theme -------------------------------------------------------------- */

const THEME_KEY = 'doone.theme';

function storedTheme() {
  try {
    return localStorage.getItem(THEME_KEY);
  } catch {
    return null; // private browsing, or storage turned off
  }
}

function theme() {
  return storedTheme() || (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
}

function paintTheme() {
  const chosen = storedTheme();
  if (chosen) document.documentElement.dataset.theme = chosen;
  else delete document.documentElement.dataset.theme;
  themeBtn.textContent = theme() === 'dark' ? 'Light' : 'Dark';
}

function toggleTheme() {
  const next = theme() === 'dark' ? 'light' : 'dark';
  try {
    localStorage.setItem(THEME_KEY, next);
  } catch {
    // Without storage the choice lasts for this page only, which is still
    // better than refusing to switch.
    document.documentElement.dataset.theme = next;
  }
  paintTheme();
}

/* ---- wiring ------------------------------------------------------------- */

draft.addEventListener('keydown', (event) => {
  if (event.key === 'Enter') {
    event.preventDefault();
    addTask();
  }
});

themeBtn.addEventListener('click', toggleTheme);
soundBtn.addEventListener('click', toggleSound);
pauseBtn.addEventListener('click', togglePause);

document.addEventListener('pointerdown', unlock);
document.addEventListener('keydown', unlock);
leaveBtn.addEventListener('click', openConfirm);
keepGoing.addEventListener('click', closeConfirm);

for (const button of document.querySelectorAll('[data-outcome]')) {
  button.addEventListener('click', () => end(button.dataset.outcome));
}

// Escape is a way back out of the confirmation, not out of the session.
document.addEventListener('keydown', (event) => {
  if (event.key === 'Escape' && confirmOpen) closeConfirm();
});

// Coming back to the tab is the moment the browser is most likely to be wrong
// about the time.
document.addEventListener('visibilitychange', () => {
  if (!document.hidden) refresh();
});
window.addEventListener('pageshow', refresh);

matchMedia('(prefers-color-scheme: dark)').addEventListener('change', paintTheme);

setInterval(tick, TICK);
paintTheme();
paintSound();
refresh();
