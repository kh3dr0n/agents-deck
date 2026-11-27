// The phone page: the deck as the boards show it, in a phone's browser on the
// network listener (:7341). Paired once with the code from `agentctl pair`
// (POST /v1/pair/browser sets a cookie); then /v1/events drives three views,
// as on a board: the deck, "Needs you", and an agent's card.
import {
  setSkew, rel, fmtN, fmtCost, ctxPct, poseOf, tileMeta, pillText, hungry, HAT_COLORS,
  spriteSVG,
} from './deck-core.js';
import { petSVG } from './pets.js';

const NS = 'http://www.w3.org/2000/svg';
const SPOTS = 16; // the "Needs you" grid (docs/protocol.md)
const TOOL_COLORS = { claude: '#C98B6B', codex: '#4FB3A6' };

const S = { agents: [], view: 'deck', open: null, err: '', busy: false, live: false };
const app = document.getElementById('app');

function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v === true ? '' : String(v));
  }
  for (const k of kids.flat()) if (k !== null && k !== undefined && k !== false) el.append(k.nodeType ? k : String(k));
  return el;
}

async function api(method, path, body) {
  const r = await fetch(path, {
    method, credentials: 'same-origin',
    headers: body ? { 'Content-Type': 'application/json' } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  let data = null;
  try { data = await r.json(); } catch { /* 204 */ }
  if (!r.ok) { const e = new Error(data?.error || `${r.status}`); e.status = r.status; throw e; }
  return data;
}

// ---------------------------------------------------------------- critters
const svgCache = new Map();
function svgNode(key, make) {
  let n = svgCache.get(key);
  if (!n) {
    const doc = new DOMParser().parseFromString(make().replace('<svg ', `<svg xmlns="${NS}" `), 'image/svg+xml');
    n = document.importNode(doc.documentElement, true);
    svgCache.set(key, n);
  }
  return n.cloneNode(true);
}
function critter(a) {
  const pose = poseOf(a);
  if (a.pet) {
    const k = JSON.stringify(['pet', a.pet.stage, a.pet.mood, !!a.pet.ready, a.pet.hat?.shape, a.pet.hat?.color, a.hat?.color, pose]);
    return h('span', { class: 'spr pet dk', 'aria-hidden': 'true' }, svgNode(k, () => petSVG(a.pet, { hat: a.hat, pose })));
  }
  const k = `${pose}|${a.tool}|${a.hat ? `${a.hat.shape}/${a.hat.color}` : ''}`;
  return h('span', { class: 'spr c dk', 'aria-hidden': 'true' }, svgNode(k, () => spriteSVG(pose, a.tool, a.hat)));
}

// ---------------------------------------------------------------- tiles
const nameOf = (a) => a.title || a.folder || 'agent';
const chipColor = (a) => (a.account ? (HAT_COLORS[a.account.color] || HAT_COLORS.ink)[0] : TOOL_COLORS[a.tool] || '#E8E4DC');
function tileClass(a) {
  if (a.status === 'waiting') return 'wait';
  if (a.status === 'error') return 'err';
  if (hungry(a)) return 'hungry';
  if (['idle', 'starting', 'exited'].includes(a.status)) return 'idle';
  return 'run';
}
// A tile is kept per agent (and per page) and filled again in place when it
// changes: a finger already on it keeps it.
const tiles = new Map();
function tile(a, where) {
  const key = `${where}/${a.id}`;
  let t = tiles.get(key);
  if (!t) {
    const el = h('button', { type: 'button', class: 'tile', onclick: () => { S.open = a.id; draw(); } });
    t = { el, sig: '' };
    tiles.set(key, t);
  }
  const sig = JSON.stringify(tileSig(a));
  if (t.sig === sig) return t.el;
  t.sig = sig;
  const cls = tileClass(a);
  const pct = a.status === 'running' ? ctxPct(a) : 0;
  const ring = h('i', { class: 'ring', 'aria-hidden': 'true', hidden: !pct });
  ring.style.setProperty('--p', `${pct}%`);
  const ch = h('i', { class: 'ch', 'aria-hidden': 'true' });
  ch.style.background = cls === 'wait' ? '#0A0A0A' : chipColor(a);
  const qb = a.queued ? h('span', { class: 'qb' }, `+${a.queued}`) : null;
  t.el.className = `tile ${cls}`;
  t.el.setAttribute('aria-label', `${nameOf(a)}, ${a.status === 'waiting' ? 'needs you' : tileMeta(a)}`);
  t.el.replaceChildren(...[ring, ch, qb, critter(a), h('span', { class: 'tn' }, nameOf(a)), h('span', { class: 'tm' }, tileMeta(a))].filter(Boolean));
  return t.el;
}
const frees = [];
const free = (i) => (frees[i] ||= h('div', { class: 'tile free nyfree', 'aria-hidden': 'true' }));
// fill puts nodes in el in order, moving only what moved.
function fill(el, nodes) {
  const now = [...el.children];
  if (now.length === nodes.length && now.every((n, i) => n === nodes[i])) return;
  el.replaceChildren(...nodes);
}

const bySlot = () => [...S.agents].sort((x, y) => (x.slot ?? 0) - (y.slot ?? 0));
const onNeedsYou = (a) => ['starting', 'running', 'waiting', 'error'].includes(a.status) || hungry(a);
function needsYouSpots() {
  const spots = Array(SPOTS).fill(null);
  let placed = 0;
  for (const a of S.agents) {
    const s = a.attentionSlot || 0;
    if (s >= 1 && s <= SPOTS && !spots[s - 1]) { spots[s - 1] = a; placed++; }
  }
  const wanting = bySlot().filter(onNeedsYou);
  if (!placed && wanting.length) { // an older service: no spots, deck order
    wanting.slice(0, SPOTS).forEach((a, i) => { spots[i] = a; });
    return { spots, count: wanting.length };
  }
  return { spots, count: placed + wanting.filter((a) => !a.attentionSlot).length };
}

// ---------------------------------------------------------------- full screen
// The browser's bars hidden, as on a board. Remembered on this phone: the
// next tap after a reload goes full screen again (browsers only allow it on
// a tap).
const FS_KEY = 'deck-fullscreen';
const root = document.documentElement;
const canFull = () => !!(root.requestFullscreen || root.webkitRequestFullscreen);
const isFull = () => !!(document.fullscreenElement || document.webkitFullscreenElement);
const wantFull = (v) => { try { if (v === undefined) return localStorage.getItem(FS_KEY) === '1'; localStorage.setItem(FS_KEY, v ? '1' : '0'); } catch { /* private window */ } return false; };
async function enterFull() {
  try {
    if (root.requestFullscreen) await root.requestFullscreen({ navigationUI: 'hide' });
    else root.webkitRequestFullscreen?.();
  } catch { /* refused: stays in the page */ }
}
async function toggleFull() {
  if (isFull()) { wantFull(false); try { await (document.exitFullscreen || document.webkitExitFullscreen).call(document); } catch { /* already out */ } return; }
  wantFull(true);
  await enterFull();
}
document.addEventListener('fullscreenchange', () => draw());
document.addEventListener('webkitfullscreenchange', () => draw());
document.addEventListener('click', (e) => {
  if (wantFull() && !isFull() && canFull() && !e.target.closest?.('.pfs')) enterFull();
}, true);

// ---------------------------------------------------------------- views
function counts() {
  const wait = S.agents.filter((a) => a.status === 'waiting' || a.status === 'error').length;
  const run = S.agents.filter((a) => a.status === 'running' || a.status === 'starting').length;
  return [wait && `${wait} wait`, run && `${run} run`].filter(Boolean).join(' · ') || `${S.agents.length} idle`;
}
// The bar is made once and its words changed in place (a finger on a tab or
// the full-screen button keeps it).
const B = {};
function bar() {
  if (!B.el) {
    const tab = (v, label) => h('button', { type: 'button', class: 'ptab', onclick: () => { S.view = v; draw(); } }, label);
    B.count = h('span', { class: 'pcount' });
    B.fs = canFull() ? h('button', { type: 'button', class: 'pfs', onclick: toggleFull }) : null;
    B.deck = tab('deck', 'Deck');
    B.needs = tab('needs', 'Needs you');
    B.el = h('header', { class: 'pbar' },
      h('div', { class: 'pttl' }, h('b', {}, 'agents'), B.count, B.fs),
      h('nav', { class: 'ptabs' }, B.deck, B.needs));
  }
  const { count } = needsYouSpots();
  B.count.className = `pcount${S.live ? '' : ' off'}`;
  B.count.textContent = S.live ? counts() : 'connecting…';
  for (const [v, el] of [['deck', B.deck], ['needs', B.needs]]) {
    el.classList.toggle('on', S.view === v);
    el.setAttribute('aria-pressed', S.view === v ? 'true' : 'false');
  }
  B.needs.textContent = count ? `Needs you · ${count}` : 'Needs you';
  if (B.fs) {
    const label = isFull() ? 'Leave full screen' : 'Full screen';
    B.fs.setAttribute('aria-label', label);
    B.fs.title = label;
    B.fs.textContent = isFull() ? '⤡' : '⤢';
  }
  return B.el;
}
const grids = { deck: h('section', { class: 'pgrid' }), needs: h('section', { class: 'pgrid ny' }) };
const empty = h('p', { class: 'pempty' }, 'No agents yet. Start one on the computer: agentctl new');
function deckView() {
  const list = bySlot();
  if (!list.length) return empty;
  fill(grids.deck, list.map((a) => tile(a, 'deck')));
  return grids.deck;
}
function needsView() {
  fill(grids.needs, needsYouSpots().spots.map((a, i) => (a ? tile(a, 'needs') : free(i))));
  return grids.needs;
}

function card(a) {
  const close = () => { S.open = null; S.err = ''; draw(); };
  const w = a.status === 'waiting' ? a.waiting : null;
  const act = async (path, body) => {
    if (S.busy) return;
    S.busy = true; S.err = ''; draw();
    try { await api('POST', path, body); } catch (e) { S.err = e.status === 403 ? `Not allowed: ${e.message}` : e.message; }
    S.busy = false; draw();
  };
  const ask = w ? h('div', { class: 'pask' },
    h('p', { class: 'pq' }, w.kind === 'permission' ? (w.title || 'Allow this?') : (w.title || w.context || 'It asks you')),
    w.detail ? h('pre', { class: 'pdt' }, w.kind === 'permission' ? w.detail : w.detail) : null,
    w.context && w.kind === 'permission' ? h('p', { class: 'pctx' }, w.context) : null,
    (w.options || []).length
      ? h('div', { class: 'popts' }, w.options.map((o) => h('button', { type: 'button', class: `popt${o.primary ? ' p' : ''}${o.selected ? ' sel' : ''}`, disabled: S.busy,
        onclick: () => act(`/v1/agents/${encodeURIComponent(a.id)}/answer`, { promptId: w.id, key: o.key }) },
        h('span', { class: 'pk' }, o.key), h('span', {}, o.label))))
      : h('p', { class: 'pctx' }, 'Type the answer at its terminal.')) : null;
  const err = a.status === 'error' && a.error?.message ? h('p', { class: 'perr' }, a.error.message) : null;
  const ctx = a.context?.window ? `${fmtN(a.context.used)} / ${fmtN(a.context.window)} · ${ctxPct(a)}%` : '–';
  const t = a.tokens || {};
  const nums = h('dl', { class: 'pnums' },
    ...[['context', ctx], ['tokens in', fmtN(t.input)], ['tokens out', fmtN(t.output)], ['cache read', fmtN(t.cacheRead)],
      ['cost', `${fmtCost(a.costUsd)} est`], ['turns', String(a.turns || 0)],
      ['model', a.modelLabel || a.model || '–'], ['folder', a.folder || '–']].flatMap(([k, v]) => [h('dt', {}, k), h('dd', {}, v)]));
  const last = a.lastPrompt ? h('div', { class: 'plast' }, h('span', { class: 'eyebrow' }, 'last prompt'), h('p', {}, a.lastPrompt)) : null;
  const answer = (a.status === 'idle' || a.status === 'exited') && a.lastAnswer
    ? h('div', { class: 'plast' }, h('span', { class: 'eyebrow' }, `answer · ${rel(a.lastAnswerAt || a.statusSince)} ago`), h('p', {}, a.lastAnswer)) : null;
  const canType = !a.external || a.app;
  return h('div', { class: 'pcardwrap', onclick: (e) => { if (e.target === e.currentTarget) close(); } },
    h('article', { class: `pcard ${tileClass(a)}`, role: 'dialog', 'aria-label': nameOf(a) },
      h('div', { class: 'pchead' },
        h('div', { class: `pcspr tile ${tileClass(a)}` }, critter(a)),
        h('div', { class: 'pcname' }, h('b', {}, nameOf(a)), h('span', {}, pillText(a))),
        h('button', { type: 'button', class: 'pclose', 'aria-label': 'Close', onclick: close }, '×')),
      ask, err, S.err ? h('p', { class: 'perr' }, S.err) : null,
      h('div', { class: 'pacts' },
        h('button', { type: 'button', class: 'pbtn', disabled: S.busy, onclick: () => act(`/v1/agents/${encodeURIComponent(a.id)}/focus`) }, 'focus terminal'),
        canType && (a.status === 'running' || a.status === 'waiting')
          ? h('button', { type: 'button', class: 'pbtn', disabled: S.busy, onclick: () => act(`/v1/agents/${encodeURIComponent(a.id)}/interrupt`) }, 'interrupt') : null),
      nums, last, answer));
}

function pairView() {
  const input = h('input', { id: 'code', type: 'text', inputmode: 'text', autocomplete: 'one-time-code', autocapitalize: 'characters',
    autocorrect: 'off', spellcheck: 'false', maxlength: '9', placeholder: 'XXXX-XXXX', 'aria-label': 'Pairing code',
    value: S.code || '' });
  // Shown as typed: upper case, a dash after four.
  input.addEventListener('input', () => {
    const v = input.value.toUpperCase().replace(/[^A-Z0-9]/g, '').slice(0, 8);
    input.value = v.length > 4 ? `${v.slice(0, 4)}-${v.slice(4)}` : v;
  });
  const submit = async (e) => {
    e.preventDefault();
    if (S.busy) return;
    S.busy = true; S.err = '';
    try {
      await api('POST', '/v1/pair/browser', { code: input.value });
      S.busy = false; start();
    } catch (err) {
      S.busy = false; S.err = err.message; draw();
    }
  };
  return h('form', { class: 'ppair', onsubmit: submit },
    h('h1', {}, 'agents deck'),
    h('p', {}, 'Pair this browser with the deck. On the computer, run:'),
    h('pre', {}, 'agentctl pair phone'),
    h('p', {}, 'and open the link it prints on this phone, or type its code here within 2 minutes.'),
    input,
    h('button', { type: 'submit', class: 'pbtn p' }, 'Pair'),
    S.err ? h('p', { class: 'perr' }, S.err) : null);
}

// Each part is redrawn only when what it shows changed, so a finger already
// on a button doesn't lose it to a state event, and the critters keep moving.
const tileSig = (a) => [a.id, a.slot, a.attentionSlot, tileClass(a), nameOf(a), tileMeta(a), poseOf(a), ctxPct(a), a.queued,
  a.tool, a.hat?.shape, a.hat?.color, a.account?.color, a.pet && [a.pet.stage, a.pet.mood, a.pet.ready, a.pet.hat?.shape]];
const parts = { mode: '', bar: null, barSig: '', grid: null, gridSig: '', card: null, cardSig: '' };
function draw() {
  if (S.view === 'pair') {
    if (parts.mode !== 'pair') { parts.mode = 'pair'; app.replaceChildren(pairView()); app.querySelector('#code')?.focus(); return; }
    const old = app.querySelector('.ppair .perr');
    old?.remove();
    if (S.err) app.querySelector('.ppair').append(h('p', { class: 'perr' }, S.err));
    return;
  }
  if (parts.mode !== 'deck') { parts.mode = 'deck'; parts.barSig = parts.gridSig = parts.cardSig = ''; parts.grid = parts.card = null; app.replaceChildren(); }
  const open = S.open && S.agents.find((a) => a.id === S.open);
  if (S.open && !open) S.open = null;
  const barSig = JSON.stringify([S.view, S.live, S.live && counts(), needsYouSpots().count, isFull()]);
  if (barSig !== parts.barSig) { const n = bar(); if (n.parentNode !== app) app.prepend(n); parts.barSig = barSig; }
  const gridSig = JSON.stringify([S.view, S.agents.map(tileSig)]);
  if (gridSig !== parts.gridSig) {
    const n = S.view === 'needs' ? needsView() : deckView();
    if (parts.grid !== n) { parts.grid ? parts.grid.replaceWith(n) : app.append(n); parts.grid = n; }
    parts.gridSig = gridSig;
    // forget the tiles of agents that left
    const ids = new Set(S.agents.map((a) => a.id));
    for (const k of tiles.keys()) if (!ids.has(k.slice(k.indexOf('/') + 1))) tiles.delete(k);
  }
  const cardSig = open ? JSON.stringify([tileSig(open), pillText(open), open.waiting, open.error, open.tokens, open.context, open.costUsd,
    open.turns, open.lastPrompt, open.lastAnswer, open.modelLabel, S.busy, S.err]) : '';
  if (cardSig !== parts.cardSig) {
    parts.card?.remove();
    parts.card = open ? card(open) : null;
    if (parts.card) app.append(parts.card);
    parts.cardSig = cardSig;
  }
}

// ---------------------------------------------------------------- live
let es = null;
function apply(st) {
  if (st.server?.time) setSkew(Date.parse(st.server.time) - Date.now());
  S.agents = st.agents || [];
  S.live = true;
  draw();
}
// A link from `agentctl pair` carries the code: https://…/#code=ABCD-EFGH.
// Taken out of the address at once, so it isn't kept in the history.
function codeFromLink() {
  const m = /(?:^#|&)code=([A-Za-z0-9-]{4,12})/.exec(location.hash);
  if (location.hash) history.replaceState(null, '', location.pathname);
  return m ? m[1].toUpperCase() : '';
}
S.code = codeFromLink();
async function start() {
  try {
    apply(await api('GET', '/v1/state'));
  } catch (e) {
    if (e.status === 401 && S.code) {
      const code = S.code;
      S.code = '';
      try { await api('POST', '/v1/pair/browser', { code }); return start(); } catch (err) { S.err = err.message; S.code = code; }
    }
    if (e.status === 401) { S.view = 'pair'; draw(); return; }
    S.live = false; draw();
    setTimeout(start, 3000);
    return;
  }
  if (S.view === 'pair') S.view = 'deck';
  draw();
  es?.close();
  es = new EventSource('/v1/events');
  es.addEventListener('state', (ev) => { try { apply(JSON.parse(ev.data)); } catch { /* skip a bad frame */ } });
  es.onerror = () => {
    S.live = false; draw();
    if (es.readyState === EventSource.CLOSED) { es = null; setTimeout(start, 3000); } // revoked, or the deck restarted
  };
}

// Swipe left or right: the deck and "Needs you", as on the boards.
let x0 = null;
app.addEventListener('touchstart', (e) => { x0 = S.open ? null : e.touches[0].clientX; }, { passive: true });
app.addEventListener('touchend', (e) => {
  if (x0 === null || S.view === 'pair') return;
  const dx = e.changedTouches[0].clientX - x0;
  if (Math.abs(dx) > 60) { S.view = dx < 0 ? 'needs' : 'deck'; draw(); }
  x0 = null;
}, { passive: true });

// Keep the screen on while the page is in front (a phone on the desk).
let lock = null;
async function wake() {
  try { if ('wakeLock' in navigator && document.visibilityState === 'visible' && !lock) lock = await navigator.wakeLock.request('screen'); lock?.addEventListener('release', () => { lock = null; }); } catch { lock = null; }
}
document.addEventListener('visibilitychange', wake);
document.addEventListener('click', wake, { once: true });

// "2m ago" keeps moving between state events.
setInterval(() => { if (S.live && S.view !== 'pair' && !S.busy) draw(); }, 30000);

start();
wake();
