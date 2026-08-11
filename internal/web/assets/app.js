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

const $ = (id) => document.getElementById(id);

const app = $('app');
const screenPick = $('screen-pick');
const screenFocus = $('screen-focus');
const list = $('list');
const empty = $('empty');
const draft = $('draft');
const noteEl = $('note');
const themeBtn = $('theme');
const focusTitle = $('focus-title');
const focusRunning = $('focus-running');
const focusEnding = $('focus-ending');
const meterFill = $('meter-fill');
const timeLabel = $('time-label');
const endingLine = $('ending-line');
const pauseBtn = $('pause');
const leaveBtn = $('leave');
const veil = $('veil');
const keepGoing = $('keep-going');
const alertEl = $('alert');

// How long the cross-fade takes to hand one screen to the other. It matches
// the transition in app.css.
const HANDOVER = 440;
const TICK = 250;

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
  goto(next.phase);
  render();
}

/* ---- time --------------------------------------------------------------- */

function setAnchor(session) {
  anchor = session
    ? {
        remaining: session.remaining_ms,
        total: session.total_ms || 1,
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

function clock(ms) {
  const total = Math.max(0, Math.ceil(ms / 1000));
  const minutes = String(Math.floor(total / 60)).padStart(2, '0');
  const seconds = String(total % 60).padStart(2, '0');
  return `${minutes}:${seconds}`;
}

function paintTime() {
  if (!anchor) return;
  const left = remainingNow();
  const done = ((anchor.total - left) / anchor.total) * 100;
  meterFill.style.width = `${Math.min(100, Math.max(0, done))}%`;
  timeLabel.textContent = anchor.paused
    ? `Paused · ${clock(left)} left`
    : `${clock(left)} left`;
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

  if (view.phase === 'pick') renderList(view.tasks || []);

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
  const next = await send('/api/tasks', { text });
  if (!next) return;
  draft.value = '';
  apply(next);
  draft.focus();
}

async function start(taskID, minutes) {
  const next = await send('/api/session/start', { task_id: taskID, minutes });
  if (!next) return;
  note = '';
  view = next;
  setAnchor(next.session);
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
pauseBtn.addEventListener('click', togglePause);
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
refresh();
