// DDEV web UI for `ddev gui`. Plain DOM code, no build step: the page
// runs under a strict Content-Security-Policy, so nothing is inlined and all
// text goes in through textContent.
'use strict';

const state = {
  projects: [],
  // loaded is whether the first status came, before which no projects does
  // not mean there are none.
  loaded: false,
  jobs: [],
  router: '',
  selected: '',
  filter: '',
  // show is which projects the list shows: all, up, or down.
  show: localStorage.getItem('ddev.show') || 'all',
  detail: null,
  detailFor: '',
  detailStatus: '',
  tab: localStorage.getItem('ddev.tab') || 'overview',
  jobId: 0,
  jobSource: null,
  logSource: null,
  desktop: false,
  error: '',
  // wanted holds a project's requested Xdebug and XHGui states until its
  // detail is reloaded, so a switch does not flip back while its job runs.
  wanted: {},
  logService: 'web',
  registry: null,
  types: null,
  seenJobs: new Set(),
  // afterJob maps a job started here to what runs once it succeeds. A run
  // that returns false runs again on the next status.
  afterJob: new Map(),
  // shownJobs are the jobs the panel has shown, so a finished one doesn't
  // take it again.
  shownJobs: new Set(),
  // endedJobs maps the jobs whose output ended here to their error.
  endedJobs: new Map(),
  // view is home, project, shared, or multi: what the detail area shows.
  view: 'home',
  // messages are DDEV's tips and notices, from /api/messages.
  messages: null,
  // shared holds the router's and SSH agent's status, from /api/shared.
  shared: null,
  sharedLog: 'ddev-router',
  tipIndex: Math.floor(Math.random() * 1000),
  // picked are the projects chosen with Ctrl+click or Shift+click, for an
  // action on several at once; pickFrom is where a Shift+click range starts.
  picked: [],
  pickFrom: '',
  pickReturn: '',
  // news are the latest posts of the DDEV blog, from /api/news.
  news: null,
  // conn is the status stream: connecting, ok, or lost.
  conn: 'connecting',
};

// h builds an element. Attributes starting with "on" are listeners.
function h(tag, attrs, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else if (k === 'class') el.className = v;
    else if (v === true) el.setAttribute(k, '');
    else el.setAttribute(k, v);
  }
  for (const c of children.flat()) {
    if (c === undefined || c === null || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return el;
}

const $ = (id) => document.getElementById(id);

// MOD is the key that adds a project to the selection with a click.
const MOD = /Mac|iPhone|iPad/.test(navigator.platform) ? 'Cmd' : 'Ctrl';

// NO_AUTO keeps macOS from correcting or capitalizing what a text field
// takes, such as project names and paths.
const NO_AUTO = { autocapitalize: 'off', autocorrect: 'off', spellcheck: 'false' };

function closeButton(label, onclick) {
  return h('button', { class: 'close-btn i-x', type: 'button', title: label, 'aria-label': label, onclick });
}

function icon(name, cls = '') {
  return h('i', { class: `i i-${name} ${cls}`, 'aria-hidden': 'true' });
}

function toast(text, isError, action) {
  const t = h('div', { class: 'toast' + (isError ? ' error' : '') }, h('span', {}, text),
    action ? h('button', { class: 'btn small', type: 'button', onclick: () => { t.remove(); action.run(); } }, action.label) : null,
    closeButton('Dismiss', () => t.remove()));
  $('toasts').append(t);
  // A toast with an action waits for it, or for Dismiss.
  if (!action) setTimeout(() => t.remove(), isError ? 9000 : 4000);
}

async function post(url, params) {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded', 'X-DDEV-Dashboard': '1' },
    body: new URLSearchParams(params || {}),
  });
  if (!res.ok) {
    throw new Error((await res.text()).trim() || res.statusText);
  }
  return res.status === 204 ? null : res.json();
}

// runJob starts a job and shows its output. It returns the job, or null
// when it did not start.
async function runJob(url, params, openActivity = true) {
  try {
    const job = await post(url, params);
    showJob(job.id, openActivity);
    return job;
  } catch (e) {
    toast(e.message, true);
    return null;
  }
}

function copy(text) {
  navigator.clipboard.writeText(text).then(
    () => toast('Copied: ' + text),
    () => toast('Copy failed', true),
  );
}

function copyButton(text) {
  return h('button', { class: 'copy-btn i-copy', title: 'Copy', 'aria-label': 'Copy', type: 'button', onclick: () => copy(text) });
}

function copyable(text, display, cls = '') {
  // A command wraps after its "&&" rather than inside a word such as
  // export-db.
  display ||= h('span', {}, text.split(/(?<=&&) /).flatMap((part, i) => [i ? ' ' : '', h('span', { class: 'cmd-part' }, part)]));
  return h('span', { class: 'copyable ' + cls }, display, copyButton(text));
}

function link(url, text) {
  return h('a', { href: url, target: '_blank', rel: 'noopener noreferrer' }, text || url);
}

const DOCS = 'https://docs.ddev.com/en/stable/';
const SPONSOR = 'https://ddev.com/sponsor';

function docLink(page, label = 'Docs', title) {
  return h('a', { class: 'doc-link', href: DOCS + page, target: '_blank', rel: 'noopener noreferrer', title: title || 'Read more on docs.ddev.com' }, label, icon('ext', 'ext'));
}

// helpLink is a "?" to a docs page about the thing next to it.
function helpLink(page, about) {
  const label = `About ${about} on docs.ddev.com`;
  return h('a', { class: 'help-link', href: DOCS + page, target: '_blank', rel: 'noopener noreferrer', title: label, 'aria-label': label }, '?');
}

// richText shows the remote config's markup: `code`, *emphasis*, and URLs.
function richText(s) {
  const out = [];
  const re = /`([^`]+)`|\*([^*]+)\*|(https?:\/\/[^\s<>"]*[^\s<>".,;:!?)'’])/g;
  let last = 0;
  let m;
  while ((m = re.exec(s))) {
    out.push(s.slice(last, m.index));
    out.push(m[1] ? h('code', {}, m[1]) : m[2] ? h('em', {}, m[2]) : link(m[3]));
    last = re.lastIndex;
  }
  out.push(s.slice(last));
  return out;
}

// Status classes: running, paused/starting (amber), stopped (grey), the
// rest red.
function statusClass(status) {
  if (!status) return '';
  if (status === 'running' || status === 'healthy') return 'running';
  if (status === 'stopped' || status === 'unknown') return '';
  if (status === 'paused' || status.startsWith('starting')) return 'paused';
  return 'bad';
}

// jobTouches is whether job j acts on the project called name. A global job
// acts on every project, unless it names the ones it acts on.
function jobTouches(j, name) {
  return j.project === name || (j.project === '' && (!j.projects || j.projects.includes(name)));
}

function runningJobFor(name) {
  return state.jobs.find((j) => !j.done && jobTouches(j, name));
}

// ---------- status stream ----------

function connectEvents() {
  const es = new EventSource('/api/events');
  es.addEventListener('open', () => { state.conn = 'ok'; renderStatus(); });
  es.addEventListener('error', () => { state.conn = 'lost'; renderStatus(); });
  es.addEventListener('show', (ev) => showTarget(JSON.parse(ev.data)));
  es.addEventListener('status', (ev) => {
    const st = JSON.parse(ev.data);
    state.loaded = true;
    state.projects = st.projects || [];
    state.jobs = st.jobs || [];
    markEnded(state.jobs);
    state.router = st.router || '';
    state.sshAgent = st.ssh_agent || '';
    state.desktop = !!st.desktop;
    state.error = st.error || '';
    state.conn = 'ok';
    const banner = $('error-banner');
    banner.textContent = st.error || '';
    banner.classList.toggle('hidden', !st.error);
    // A warning, such as a ddev replaced since the server started, leaves
    // the actions alone, unlike an error.
    const warning = $('warning-banner');
    warning.textContent = st.warning || '';
    warning.classList.toggle('hidden', !st.warning);
    renderStatus();
    renderProjects();
    renderJobs();
    if (state.view === 'shared' && st.router + st.ssh_agent !== lastShared) loadShared();
    lastShared = st.router + st.ssh_agent;
    const p = state.view === 'project' ? selectedProject() : null;
    if (p && (p.name !== state.detailFor || p.status !== state.detailStatus)) {
      loadDetail();
    } else {
      renderDetail();
    }
    // A deleted project leaves the start page in its place.
    if (state.view === 'project' && !p && state.selected && state.projects.length && !st.error) goHome();
  });
}

let lastShared = '';

// renderStatus sums up the server connection, Docker, the router and the
// SSH agent in one pill, which names the first problem.
function renderStatus() {
  const services = [['Router', state.router], ['SSH agent', state.sshAgent]];
  const docker = dockerUnreachable() ? 'unreachable' : state.error ? 'error' : 'connected';
  let text = 'Connecting…';
  let cls = '';
  if (state.conn === 'lost') {
    [text, cls] = ['Disconnected, retrying…', 'bad'];
  } else if (state.error) {
    [text, cls] = [docker === 'unreachable' ? 'Docker unreachable' : 'Error', 'bad'];
  } else if (state.conn === 'ok') {
    const active = services.filter(([, v]) => v && v !== 'disabled');
    const problem = active.find(([, v]) => !['healthy', 'stopped'].includes(v));
    // A stopped service is no problem: it starts with the next project.
    const stopped = active.filter(([, v]) => v === 'stopped');
    if (problem) [text, cls] = [`${problem[0]} ${problem[1]}`, statusClass(problem[1]) === 'bad' ? 'bad' : 'warn'];
    else if (!stopped.length) [text, cls] = ['All services running', 'ok'];
    else if (stopped.length === active.length) [text, cls] = ['Services stopped', ''];
    else [text, cls] = [`${stopped[0][0]} stopped`, ''];
  }
  // Without Docker the global actions could only fail.
  for (const id of ['btn-start-all', 'btn-stop-all', 'btn-poweroff']) $(id).disabled = !!state.error;
  const el = $('status');
  el.className = 'status-button ' + (cls === 'ok' ? '' : cls);
  el.querySelector('.dot').className = 'dot ' + (cls === 'ok' ? 'running' : cls === 'warn' ? 'paused' : cls);
  $('status-text').textContent = text;
  el.title = services.map(([l, v]) => `${l}: ${v || 'unknown'}`).join(' · ') + ` · Docker: ${docker}. Click for the shared services.`;
}

// ---------- project list ----------

function selectedProject() {
  return state.projects.find((p) => p.name === state.selected);
}

function setView(view) {
  if (state.view === 'shared' && view !== 'shared') stopLogs();
  state.view = view;
  if (view !== 'multi') state.picked = [];
  $('nav-home').classList.toggle('selected', view === 'home');
  $('nav-shared').classList.toggle('selected', view === 'shared');
}

function goHome() {
  stopLogs();
  setView('home');
  state.selected = '';
  renderProjects();
  renderDetail();
}

function selectProject(name) {
  const wasProject = state.view === 'project';
  state.pickFrom = name;
  setView('project');
  if (state.selected === name) {
    if (!wasProject) { renderProjects(); renderDetail(); }
    // Selecting the project again reloads it, for a change made in a
    // terminal, such as `ddev xhgui on`, which leaves its status alone.
    loadDetail();
    return;
  }
  state.selected = name;
  state.detail = null;
  state.detailFor = '';
  stopLogs();
  renderProjects();
  renderDetail();
  loadDetail();
}

// pick adds or removes a project from the selection, or with range adds the
// listed projects from pickFrom to it. Ctrl+click starts from the project
// shown, as in a file manager; a checkbox (fresh) starts from none. The
// selection stays until it is empty or cleared.
function pick(name, { range = false, fresh = false } = {}) {
  const shown = state.view === 'project' ? state.selected : '';
  if (state.view !== 'multi') state.pickReturn = shown;
  let picked = state.view === 'multi' ? [...state.picked] : shown && !fresh ? [shown] : [];
  if (range && state.pickFrom) {
    const names = shownProjects().map((p) => p.name);
    const [a, b] = [names.indexOf(state.pickFrom), names.indexOf(name)].sort((x, y) => x - y);
    if (a >= 0) picked = [...new Set([...picked, ...names.slice(a, b + 1)])];
  } else if (state.view === 'multi' || fresh || name !== shown) {
    picked = picked.includes(name) ? picked.filter((n) => n !== name) : [...picked, name];
    state.pickFrom = name;
  }
  if (!picked.length) {
    clearPicks();
    return;
  }
  setView('multi');
  state.picked = picked;
  state.selected = '';
  stopLogs();
  renderProjects();
  renderDetail();
}

// clearPicks goes back to the project shown before the selection began.
function clearPicks() {
  const back = state.pickReturn;
  state.pickReturn = '';
  if (back && state.projects.some((p) => p.name === back)) selectProject(back); else goHome();
}

// Chips that narrow the list to running or stopped projects, with counts.
function renderChips() {
  const up = state.projects.filter((p) => isUp(p.status)).length;
  const chips = [['all', 'All', state.projects.length], ['up', 'Running', up], ['down', 'Stopped', state.projects.length - up]];
  $('status-chips').replaceChildren(...chips.map(([id, label, n]) => h('button', {
    class: 'chip' + (state.show === id ? ' active' : ''),
    'aria-pressed': state.show === id ? 'true' : 'false',
    onclick: () => { state.show = id; localStorage.setItem('ddev.show', id); renderProjects(); selectShown(); },
  }, label + ' ', h('span', { class: 'chip-count' }, String(n)))));
}

// filteredProjects are the listed projects, best match first, each with the
// indexes of the letters of its name that the filter matched.
function filteredProjects() {
  const listed = state.projects.filter((p) => state.show === 'all' || (state.show === 'up') === isUp(p.status));
  return fuzzyFilter(state.filter, listed, (p) => p.name,
    { fields: (p) => [p.type, p.status, (p.approot || '').split(/[\\/]/).pop()] });
}

function shownProjects() {
  return filteredProjects().map((m) => m.item);
}

// selectShown keeps the detail on a listed project after the user narrows
// the list. Status updates do not call it, so a project stopped under the
// Running chip stays selected.
function selectShown() {
  if (state.view !== 'project') return;
  const shown = shownProjects();
  if (shown.length && !shown.some((p) => p.name === state.selected)) selectProject(shown[0].name);
}

function renderProjects() {
  renderChips();
  const list = $('project-list');
  const shown = filteredProjects();
  const focused = list.contains(document.activeElement);
  const picking = state.view === 'multi';
  list.classList.toggle('picking', picking);
  list.setAttribute('aria-multiselectable', String(picking));
  list.replaceChildren(...shown.map(({ item: p, idx }, i) => {
    const busy = runningJobFor(p.name);
    const selected = picking ? state.picked.includes(p.name) : p.name === state.selected && state.view === 'project';
    return h('li', {
      class: selected ? 'selected' : '',
      role: 'option',
      'aria-selected': String(selected),
      // One item takes Tab; the arrow keys move between them.
      tabindex: selected || (i === 0 && state.view !== 'project') ? '0' : '-1',
      'data-name': p.name,
      onclick: (e) => {
        // The row's buttons act on their own; the page still sees their
        // clicks, which opens links in the GUI app.
        if (e.target.closest('.row-actions')) return;
        if (e.ctrlKey || e.metaKey || e.shiftKey) {
          e.preventDefault();
          pick(p.name, { range: e.shiftKey });
        } else {
          selectProject(p.name);
        }
      },
      oncontextmenu: (e) => { e.preventDefault(); projectMenu(p, e.clientX, e.clientY); },
    },
    h('span', {
      class: 'lead',
      title: `Select several projects, also with ${MOD}+click or Shift+click`,
      onclick: (e) => { e.stopPropagation(); e.preventDefault(); pick(p.name, { range: e.shiftKey, fresh: true }); },
    },
    h('input', { type: 'checkbox', class: 'pick', tabindex: '-1', checked: picking && selected, 'aria-label': `Select ${p.name}` }),
      h('span', { class: 'dot ' + (busy ? 'busy' : statusClass(p.status)) })),
    h('span', { class: 'name' }, highlight(p.name, idx)),
    h('span', { class: 'end' }, h('span', { class: 'type' }, p.type), rowActions(p, busy)),
    h('span', { class: 'sub' }, busy ? busy.title + '…' : (p.url || p.status)));
  }));
  // A rebuilt list keeps the keyboard focus on its selected item.
  if (focused) (list.querySelector('li.selected') || list.querySelector('li'))?.focus();
  // Without Docker the list keeps the registered projects, whose status is
  // unknown, and the banner says why; the chips would only count zeros.
  $('status-chips').classList.toggle('hidden', !!state.error);
  const empty = $('project-empty');
  empty.textContent = !state.loaded ? 'Loading projects…'
    : state.error && !state.projects.length ? (dockerUnreachable() ? 'Projects show once Docker is reachable.' : '')
      : !state.projects.length ? 'No projects yet. Use “Add” to configure one.'
        : shown.length ? ''
          : state.filter ? `No project matches “${state.filter}”.`
            : state.show === 'up' ? 'No project is running.' : 'Every project is running.';
  empty.classList.toggle('hidden', !empty.textContent);
}

function dockerUnreachable() {
  return state.error.startsWith('Docker is not reachable');
}

// dockerDown is whether actions that need Docker, such as Start, would fail.
function dockerDown() {
  return !!state.error;
}

// ---------- project detail ----------

let detailSeq = 0;
let detailLoaded = 0;
async function loadDetail() {
  const p = selectedProject();
  if (!p) return;
  const seq = ++detailSeq;
  detailLoaded = Date.now();
  state.detailFor = p.name;
  state.detailStatus = p.status;
  try {
    const res = await fetch('/api/projects/' + encodeURIComponent(p.name));
    if (!res.ok) throw new Error((await res.text()).trim());
    const d = await res.json();
    if (seq !== detailSeq) return;
    state.detail = d;
    delete state.wanted[p.name];
  } catch (e) {
    if (seq !== detailSeq) return;
    state.detail = { error: e.message };
  }
  renderDetail();
}

// detailKey is what the panel was last built from. Rebuilding it on every
// status event would replace a control the user is clicking or typing in.
let detailKey = '';

// syncHash keeps #project=<name> in the address while a project shows, so
// that a reload shows it again.
function syncHash() {
  const hash = state.view === 'project' && state.selected ? '#project=' + encodeURIComponent(state.selected) : '';
  if (location.hash !== hash) history.replaceState(null, '', location.pathname + location.search + hash);
}

function renderDetail() {
  syncHash();
  const root = $('detail');
  const p = selectedProject();
  // The log takes the height the page leaves, as the shared view's does.
  root.classList.toggle('logs-fill', state.view === 'project' && !!p && state.tab === 'logs');
  const running = state.jobs.filter((j) => !j.done).map((j) => [j.id, j.project]);
  // A project gone with Docker leaves the start page in its place.
  const home = state.view === 'home' || (state.view === 'project' && !p && state.loaded && !state.projects.length);
  if (home && !newsRequested) loadNews();
  const key = JSON.stringify(state.view === 'home' ? ['home', state.loaded, state.messages, state.news, state.tipIndex, state.projects.map((x) => [x.name, x.status, x.type, x.url]), state.error, running]
      : state.view === 'shared' ? ['shared', state.shared, state.sharedLog]
        : state.view === 'multi' ? ['multi', state.picked, state.projects, running]
          : p ? [p, state.tab, state.detail, state.wanted, running] : ['none', state.projects.length, state.messages, state.news, state.error]);
  if (key === detailKey && root.childElementCount) return;
  detailKey = key;
  if (state.view !== 'project') {
    // The shared view keeps its log stream while its status refreshes.
    if (state.view === 'shared' && root.querySelector('.shared-view .logs-output')) {
      root.querySelector('.shared-cards').replaceWith(sharedCards());
      return;
    }
    stopLogs();
    root.dataset.project = '';
    root.replaceChildren(({ shared: sharedView, multi: multiView })[state.view]?.() || homeView());
    return;
  }
  if (!p) {
    // A project missing from the list returns with it.
    root.replaceChildren(state.projects.length ? h('div', { class: 'placeholder muted' }, 'Select a project.') : homeView());
    return;
  }
  // The logs tab keeps its stream, so it is not rebuilt on every status.
  if (state.tab === 'logs' && root.querySelector('.logs-output') && root.dataset.project === p.name) {
    root.querySelector('.detail-head').replaceWith(detailHead(p));
    root.querySelector('.toolbar').replaceWith(toolbar(p));
    return;
  }
  root.dataset.project = p.name;
  const tabs = [['overview', 'Overview'], ['services', 'Services'], ['database', 'Database'],
    ['addons', 'Add-ons'], ['snapshots', 'Snapshots'], ['logs', 'Logs']];
  const tabBar = h('nav', { class: 'tabs' }, tabs.map(([id, label]) =>
    h('button', { class: state.tab === id ? 'active' : '', type: 'button', onclick: () => setTab(id) }, label)));
  let body;
  const d = state.detail;
  if (state.tab === 'logs') {
    body = logsTab(p);
  } else if (!d) {
    body = h('p', { class: 'muted' }, 'Loading…');
  } else if (d.error) {
    body = h('p', { class: 'muted' }, d.error);
  } else {
    body = ({ overview: overviewTab, services: servicesTab, database: databaseTab,
      addons: addonsTab, snapshots: snapshotsTab })[state.tab](p, d);
  }
  root.replaceChildren(detailHead(p), toolbar(p), tabBar, body);
}

function setTab(id) {
  if (state.tab === 'logs' && id !== 'logs') stopLogs();
  state.tab = id;
  localStorage.setItem('ddev.tab', id);
  renderDetail();
}

// quickstarts maps project types to their section of the quickstart page.
const quickstarts = {
  asterios: 'asterios', backdrop: 'backdrop', cakephp: 'cakephp', codeigniter: 'codeigniter', craftcms: 'craft-cms',
  generic: 'generic', joomla: 'joomla', laravel: 'laravel', magento: 'openmage', magento2: 'magento-2', maho: 'maho',
  modx: 'modx-revolution', shopware6: 'shopware', silverstripe: 'silverstripe-cms', symfony: 'symfony', typo3: 'typo3',
  wordpress: 'wordpress', 'wp-bedrock': 'wordpress',
};

function quickstartPage(type) {
  const anchor = type.startsWith('drupal') ? 'drupal' : quickstarts[type];
  return 'users/quickstart/' + (anchor ? '#' + anchor : '');
}

function detailHead(p) {
  const busy = runningJobFor(p.name);
  return h('div', { class: 'detail-head' },
    h('div', {},
      h('h1', {}, p.name,
        h('span', { class: 'pill ' + (p.status === 'running' ? 'ok' : statusClass(p.status) === 'bad' ? 'bad' : '') }, busy ? busy.title + '…' : p.status),
        h('a', {
          class: 'badge type-link', href: DOCS + quickstartPage(p.type), target: '_blank', rel: 'noopener noreferrer',
          title: `The ${p.type} quickstart on docs.ddev.com`,
        }, p.type)),
      h('div', { class: 'sub-line' },
        p.url && isUp(p.status) ? copyable(p.url, link(p.url), 'url') : null,
        h('div', { class: 'path' }, copyable(p.approot)))),
    closeButton('Back to the start page', goHome));
}

function projectAction(p, a, params) {
  return runJob('/api/projects/' + encodeURIComponent(p.name) + '/actions/' + a, params);
}

// addonAction runs an add-on action. As `ddev add-on` says, a running
// project uses the change after a restart, so the page offers one.
// An update that finds every add-on up to date changes nothing, so it
// offers no restart.
async function addonAction(p, a, params) {
  const before = a === 'addon-update' && state.detailFor === p.name && state.detail && !state.detail.error
    ? JSON.stringify(state.detail.addons) : null;
  afterJob(await projectAction(p, a, params), () => {
    const now = state.projects.find((x) => x.name === p.name);
    if (!now || !isUp(now.status)) return;
    const offer = () => toast(`Restart ${p.name} to use the add-on changes.`, false, { label: 'Restart', run: () => projectAction(now, 'restart') });
    if (before === null) { offer(); return; }
    fetch('/api/projects/' + encodeURIComponent(p.name))
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => { if (!d || JSON.stringify(d.addons) !== before) offer(); }, offer);
  });
}

async function openIn(p, target) {
  try { await post('/api/projects/' + encodeURIComponent(p.name) + '/open/' + target); } catch (e) { toast(e.message, true); }
}

function openURL(url) {
  if (state.desktop) post('/api/open-url', { url }).catch((err) => toast(err.message, true));
  else window.open(url, '_blank', 'noopener,noreferrer');
}

function projectMenu(p, x, y) {
  const busy = !!runningJobFor(p.name) || dockerDown();
  const running = isUp(p.status);
  openMenu({ x, y }, [
    running
      ? { label: 'Stop', disabled: busy, run: () => projectAction(p, 'stop') }
      : { label: 'Start', disabled: busy, run: () => projectAction(p, 'start') },
    { label: 'Restart', disabled: busy || !running, run: () => projectAction(p, 'restart') },
    null,
    { label: 'Open site', disabled: !running || !p.url, run: () => openURL(p.url) },
    ...editors.map(([t, label]) => ({ label, run: () => openIn(p, t) })),
    { label: 'Copy path', run: () => copy(p.approot) },
    null,
    { label: 'Delete…', danger: true, disabled: busy, run: () => confirmDelete(p) },
  ]);
}

// editors are where "Open in" opens a project. The toolbar shows the folder
// on its own, and a button for the editor last chosen.
const editors = [['folder', 'Open folder'], ['vscode', 'Open in VS Code'], ['phpstorm', 'Open in PhpStorm']];
const codeEditors = editors.slice(1);

function lastEditor() {
  const t = localStorage.getItem('ddev.openIn');
  return codeEditors.find(([id]) => id === t) || codeEditors[0];
}

// splitButton is a main button with an arrow beside it for a menu of
// related actions.
function splitButton(main, label, items) {
  const caret = h('button', { class: 'btn caret i-chevron', type: 'button', title: label, 'aria-label': label, 'aria-haspopup': 'menu' });
  caret.addEventListener('click', () => (menuAnchor === caret ? menuClose() : openMenu(caret, items())));
  return h('span', { class: 'split' }, main, caret);
}

// extraURLName adds the host when one web_extra_exposed_ports entry has several URLs.
function extraURLName(x, extraURLs) {
  return extraURLs.filter((y) => y.name === x.name).length > 1 ? `${x.name} (${x.url.replace(/^https?:\/\//, '')})` : x.name;
}

// openSiteButton opens the site, with a menu for the other URLs the router
// serves when there are any.
function openSiteButton(url, extraURLs) {
  const main = h('a', { class: 'btn', href: url, target: '_blank', rel: 'noopener noreferrer' }, 'Open site', icon('ext', 'ext'));
  if (!extraURLs.length) return main;
  return splitButton(main, 'Open another URL', () => extraURLs.map((x) => ({
    label: extraURLName(x, extraURLs), title: x.url, run: () => openURL(x.url),
  })));
}

function toolbar(p) {
  const d = state.detail && !state.detail.error ? state.detail.describe : null;
  const busy = !!runningJobFor(p.name) || dockerDown();
  // A project that is starting or unhealthy is up too, and needs Stop.
  const running = isUp(p.status);
  const act = (a, params) => () => projectAction(p, a, params);
  const open = (t) => () => openIn(p, t);
  const mailpit = d && (d.mailpit_https_url || d.mailpit_url);
  const xhgui = d && d.xhgui_status === 'enabled' && (d.xhgui_https_url || d.xhgui_url);
  // URLs from web_extra_exposed_ports, such as a Vite or Astro dev server.
  const extraURLs = (d && d.extra_urls) || [];
  const [editor, editorLabel] = lastEditor();
  const more = h('button', { class: 'btn icon-btn', type: 'button', title: 'More actions', 'aria-label': 'More actions', 'aria-haspopup': 'menu' }, icon('more'));
  const detail = state.detail && !state.detail.error ? state.detail : null;
  more.addEventListener('click', () => (menuAnchor === more ? menuClose() : openMenu(more, [
    { label: 'Create snapshot', disabled: busy || !(d && d.dbinfo), run: act('snapshot') },
    { label: 'Restore the latest snapshot…', disabled: busy || !(detail && detail.snapshots.length), run: () => restoreLatest(p) },
    { label: 'Update add-ons', disabled: busy || !(detail && detail.addons.length), run: () => addonAction(p, 'addon-update') },
    null,
    { label: 'Copy site URL', disabled: !p.url, run: () => copy(p.url) },
    ...extraURLs.map((x) => ({ label: `Copy ${extraURLName(x, extraURLs)} URL`, title: x.url, run: () => copy(x.url) })),
    { label: 'Copy path', run: () => copy(p.approot) },
    { label: 'Copy the command that opens a shell', run: () => copy(`ddev ssh ${p.name}`) },
    null,
    { label: 'Delete…', danger: true, disabled: busy, run: () => confirmDelete(p) },
  ])));
  const groups = [
    [running
      ? h('button', { class: 'btn', disabled: busy, onclick: act('stop') }, 'Stop')
      : h('button', { class: 'btn primary', disabled: busy, onclick: act('start') }, 'Start'),
    h('button', { class: 'btn', disabled: busy || !running, onclick: act('restart') }, 'Restart')],
    [p.url && running ? openSiteButton(p.url, extraURLs) : null,
      mailpit && running ? h('a', { class: 'btn', href: mailpit, target: '_blank', rel: 'noopener noreferrer' }, 'Mailpit', icon('ext', 'ext')) : null,
      xhgui && running ? h('a', { class: 'btn', href: xhgui, target: '_blank', rel: 'noopener noreferrer' }, 'XHGui', icon('ext', 'ext')) : null],
    [h('button', { class: 'btn', type: 'button', onclick: open('folder') }, 'Open folder'),
      splitButton(h('button', { class: 'btn', type: 'button', onclick: open(editor) }, editorLabel), 'Open in…', () => codeEditors.map(([t, label]) => ({
        label, run: () => { localStorage.setItem('ddev.openIn', t); openIn(p, t); detailKey = ''; renderDetail(); },
      }))), more],
  ].map((g) => g.filter(Boolean)).filter((g) => g.length);
  return h('div', { class: 'toolbar' }, groups.flatMap((g, i) => (i ? [h('span', { class: 'sep' }), ...g] : g)));
}

function kv(rows) {
  return h('table', { class: 'kv' }, rows.filter((r) => r && r[1] !== undefined && r[1] !== '' && r[1] !== null)
    .map(([k, v]) => h('tr', {}, h('th', {}, k), h('td', {}, v))));
}

// debugSwitch turns Xdebug or XHGui on or off with `ddev <key> on|off`.
function debugSwitch(p, key, label, on, running, busy, help) {
  const wanted = state.wanted[p.name]?.[key];
  return h('label', { class: `row-line ${key}-switch` },
    h('span', {}, label + ' ', h('span', { class: 'muted' }, !running ? '(project stopped)'
      : wanted !== undefined ? (wanted ? 'turning on…' : 'turning off…') : (on ? 'on' : 'off')), ' ', help),
    h('input', {
      type: 'checkbox',
      class: 'toggle',
      role: 'switch',
      checked: wanted ?? on,
      disabled: !running || busy,
      onchange: async (e) => {
        state.wanted[p.name] = { ...state.wanted[p.name], [key]: e.target.checked };
        // The switch's label shows progress, and the Activity panel
        // would cover it. A failure still shows as a toast.
        if (!await runJob('/api/projects/' + encodeURIComponent(p.name) + `/actions/${key}-` + (e.target.checked ? 'on' : 'off'), undefined, false)) {
          // The panel may not rebuild, since its key can match the last one.
          delete state.wanted[p.name]?.[key];
          e.target.checked = !e.target.checked;
          renderDetail();
        }
      },
    }));
}

function overviewTab(p, d) {
  const desc = d.describe;
  const running = p.status === 'running';
  const busy = !!runningJobFor(p.name);
  const urls = desc.urls || [];
  const extraURLs = desc.extra_urls || [];
  const shell = `ddev ssh ${p.name}`;
  const config = h('div', { class: 'card' }, h('h3', {}, 'Configuration', helpLink('users/configuration/config/', 'the project configuration')), kv([
    ['PHP', desc.php_version],
    ['Web server', desc.webserver_type],
    ['Node.js', desc.nodejs_version],
    ['Docroot', desc.docroot || '(project root)'],
    ['Database', desc.database_type ? `${desc.database_type} ${desc.database_version}` : 'none'],
    ['Performance', desc.performance_mode],
    ['Mutagen', running ? desc.mutagen_status : undefined],
    ['XHProf mode', desc.xhprof_mode],
    ['Router', desc.router_disabled ? 'disabled' : desc.router],
  ]));
  const terminal = h('div', { class: 'card' }, h('h3', {}, 'Terminal', helpLink('users/usage/commands/#ssh', 'ddev ssh')),
    h('p', { class: 'muted' }, 'To open a shell, paste this into a terminal:'),
    copyable(shell));
  const urlCard = running ? h('div', { class: 'card' }, h('h3', {}, 'URLs', helpLink('users/usage/networking/', 'URLs and ports')),
    urls.length || extraURLs.length
      ? h('ul', { class: 'url-list' },
        extraURLs.map((x) => h('li', {}, h('span', { class: 'url-name' }, x.name), copyable(x.url, link(x.url)))),
        urls.map((u) => h('li', {}, copyable(u, link(u)))))
      : h('p', { class: 'muted' }, 'No URLs.')) : null;
  const debugging = h('div', { class: 'card' }, h('h3', {}, 'Debugging and profiling'),
    debugSwitch(p, 'xdebug', 'Xdebug', d.xdebug === 'on', running, busy, helpLink('users/debugging-profiling/step-debugging/', 'step debugging')),
    // `ddev xhgui` refuses the other XHProf modes.
    desc.xhprof_mode === 'xhgui' ? debugSwitch(p, 'xhgui', 'XHGui', desc.xhgui_status === 'enabled', running, busy, helpLink('users/debugging-profiling/xhprof-profiling/', 'XHGui profiling')) : null);
  // A stopped project has no URLs; this says why, where they would be.
  const stopped = p.status === 'stopped' ? h('div', { class: 'callout' },
    h('div', {}, h('strong', {}, `${p.name} is stopped.`), h('p', {}, 'Starting it builds its containers and gives it URLs.')),
    h('button', { class: 'btn primary', type: 'button', disabled: busy, onclick: () => projectAction(p, 'start') }, icon('play', 'lead'), 'Start')) : null;
  return h('div', {}, stopped,
    h('div', { class: 'columns' }, h('div', {}, config, terminal), h('div', {}, urlCard, debugging)));
}

function shellQuote(s) {
  return /^[\w@%+=:,./~-]+$/.test(s) ? s : "'" + s.replaceAll("'", "'\\''") + "'";
}

// inProject runs cmd in the project's directory. A Windows path gets
// PowerShell's syntax, since Windows PowerShell 5.1 has no &&.
function inProject(p, cmd) {
  if (/^[A-Za-z]:[\\/]/.test(p.approot)) return `cd '${p.approot.replaceAll("'", "''")}'; ${cmd}`;
  return `cd ${shellQuote(p.approot)} && ${cmd}`;
}

function servicesTab(p, d) {
  const services = Object.entries(d.describe.services || {});
  services.sort(([a], [b]) => (a === 'web' ? -1 : b === 'web' ? 1 : a === 'db' ? -1 : b === 'db' ? 1 : a.localeCompare(b)));
  if (!services.length) return h('p', { class: 'muted' }, 'No services.');
  const webUp = d.describe.services?.web?.status === 'running';
  return h('div', {}, h('p', { class: 'muted tab-intro' }, 'The containers of this project. ', helpLink('users/usage/architecture/', 'the containers')), h('table', { class: 'grid' },
    h('tr', {}, h('th', {}, 'Service'), h('th', {}, 'Status'), h('th', {}, 'URL'), h('th', {}, 'Ports'), h('th', {}, 'Image')),
    services.map(([name, s]) => {
      const url = s.https_url || s.http_url || s.host_https_url || s.host_http_url;
      const ports = (s.host_ports_mapping || []).map((m) => `${m.exposed_port}→${m.host_port}`).join(', ') || s.exposed_ports || '';
      return h('tr', {},
        h('td', { class: 'lines' }, h('strong', {}, name), s['describe-info'] ? h('div', { class: 'muted' }, s['describe-info']) : null),
        h('td', {}, h('span', { class: 'dot before ' + statusClass(s.status) }), s.status),
        h('td', { class: 'lines' }, url && s.status === 'running' ? copyable(url, link(url), 'url') : '',
          s['describe-url-port'] ? h('div', { class: 'muted' }, s['describe-url-port']) : null),
        h('td', {}, ports),
        h('td', { class: 'muted' }, s.image ? copyable(s.image) : ''));
    }),
    // The router serves these from ports of the web container.
    (d.describe.extra_urls || []).map((x) => h('tr', {},
      h('td', { class: 'lines' }, h('strong', {}, x.name), h('div', { class: 'muted' }, 'served by web')),
      h('td', {}),
      h('td', {}, webUp ? copyable(x.url, link(x.url), 'url') : ''),
      h('td', {}, `web:${x.container_port}`),
      h('td', {})))));
}

function databaseTab(p, d) {
  const db = d.describe.dbinfo;
  if (!db) return h('p', { class: 'muted' }, 'This project has no database container.');
  const host = (d.describe.services?.web?.host_https_url || d.describe.services?.web?.host_http_url || '').replace(/^https?:\/\/([^:/]+).*$/, '$1') || '127.0.0.1';
  const cli = (db.database_type || d.describe.database_type) === 'postgres' ? 'ddev psql' : 'ddev mysql';
  return h('div', { class: 'cards' },
    h('div', { class: 'card' }, h('h3', {}, 'Connection', helpLink('users/usage/database-management/', 'database management')), kv([
      ['Type', `${db.database_type || d.describe.database_type} ${db.database_version || d.describe.database_version}`],
      ['Database', db.dbname && copyable(db.dbname)],
      ['User', db.username && copyable(db.username)],
      ['Password', db.password && copyable(db.password)],
      ['From this project', copyable(`db:${db.dbPort}`)],
      ['From other projects', copyable(`ddev-${p.name}-db:${db.dbPort}`)],
      ['From the host', db.published_port > 0 ? copyable(`${host}:${db.published_port}`) : (p.status === 'running' ? 'not published' : 'start the project')],
    ])),
    h('div', { class: 'card' }, h('h3', {}, 'Tools'),
      h('p', { class: 'muted' }, 'Open a database client in a terminal:'),
      copyable(inProject(p, cli)),
      h('p', { class: 'muted' }, 'Export the database:'),
      copyable(inProject(p, 'ddev export-db --file=db.sql.gz'))));
}

function addonsTab(p, d) {
  const busy = !!runningJobFor(p.name);
  const act = (a, params) => addonAction(p, a, params);
  const input = h('input', { type: 'text', placeholder: 'Search add-ons or type owner/repo', 'aria-label': 'Add-on repository', autocomplete: 'off', role: 'combobox', 'aria-autocomplete': 'list', ...NO_AUTO });
  // WebKitGTK draws a <datalist> in the GTK theme, so the page draws the
  // suggestions, as it does for dropdowns.
  // chosen is the add-on just picked from the list, which stays closed
  // until the text changes.
  let chosen = '';
  const suggest = async () => {
    if (chosen && input.value === chosen) return;
    chosen = '';
    const found = fuzzyFilter(input.value, await loadRegistry(), (a) => a.repo.split('/').pop(), { label: (a) => a.repo, fields: (a) => [a.repo] });
    // Scattered letters match much of the registry, so only the best kind
    // of match shows: the text itself, else a typo of it, else letters.
    const kind = (m) => (m.rank ? 2 : m.near < Infinity ? 1 : 0);
    const addons = found.filter((m) => kind(m) === kind(found[0]));
    if (document.activeElement !== input) return;
    if (!addons.length) { if (menuAnchor === input) menuClose(); return; }
    openMenu(input, addons.map(({ item: a, idx }) => ({
      label: highlight(a.repo, idx),
      title: a.description || a.title,
      run: () => { chosen = input.value = a.repo; input.focus(); },
    })), { keepFocus: true });
  };
  input.addEventListener('input', suggest);
  input.addEventListener('focus', suggest);
  input.addEventListener('click', () => { if (menuAnchor !== input) { chosen = ''; suggest(); } });
  return h('div', {},
    h('form', {
      class: 'row',
      onsubmit: (e) => {
        e.preventDefault();
        if (input.value.trim()) act('addon-get', { repo: input.value.trim() });
      },
    }, input,
    h('button', { class: 'btn primary', disabled: busy }, 'Install'),
    h('button', { class: 'btn', type: 'button', disabled: busy || !d.addons.length, onclick: () => act('addon-update') }, 'Update all'),
    h('a', { href: 'https://addons.ddev.com', target: '_blank', rel: 'noopener noreferrer' }, 'Browse add-ons', icon('ext', 'ext')),
    helpLink('users/extend/using-add-ons/', 'add-ons')),
    d.addons.length
      ? h('table', { class: 'grid' },
        h('tr', {}, h('th', {}, 'Add-on'), h('th', {}, 'Version'), h('th', {}, 'Repository'), h('th', {}, '')),
        d.addons.map((a) => h('tr', {},
          h('td', {}, h('strong', {}, a.name)),
          h('td', {}, a.version),
          h('td', {}, a.repository ? link('https://github.com/' + a.repository, a.repository) : ''),
          h('td', {}, h('button', {
            class: 'btn small danger',
            disabled: busy,
            onclick: () => confirmDialog(`Remove ${a.name}?`, `This runs “ddev add-on remove ${a.name}” in ${p.name}.`, 'Remove')
              .then((ok) => ok && act('addon-remove', { addon: a.name })),
          }, 'Remove')))))
      : h('p', { class: 'muted' }, 'No add-ons installed.'));
}

async function loadRegistry() {
  if (!state.registry) {
    state.registry = fetch('/api/addons/registry').then((r) => (r.ok ? r.json() : [])).catch(() => []);
  }
  return state.registry;
}

function snapshotsTab(p, d) {
  const busy = !!runningJobFor(p.name);
  const act = (a, params) => runJob('/api/projects/' + encodeURIComponent(p.name) + '/actions/' + a, params);
  const restore = (s) => confirmDialog(`Restore ${s ? s.label : 'the latest snapshot'}?`,
    `This replaces the current database of ${p.name}.`, 'Restore')
    .then((ok) => ok && act('restore', { snapshot: s ? s.path : '' }));
  return h('div', {},
    h('div', { class: 'row' },
      h('button', { class: 'btn primary', disabled: busy || !d.describe.dbinfo, onclick: () => act('snapshot') }, 'Create snapshot'),
      h('button', { class: 'btn', disabled: busy || !d.snapshots.length, onclick: () => restore(null) }, 'Restore latest'),
      helpLink('users/usage/database-management/#snapshots', 'snapshots')),
    d.snapshots.length
      ? h('table', { class: 'grid' },
        h('tr', {}, h('th', {}, 'Snapshot'), h('th', {}, 'Created'), h('th', {}, 'Size'), h('th', {}, '')),
        d.snapshots.map((s) => h('tr', {},
          h('td', {}, s.label),
          h('td', {}, s.created),
          h('td', {}, formatSize(s.size)),
          h('td', {}, h('button', { class: 'btn small', disabled: busy, onclick: () => restore(s) }, 'Restore')))))
      : h('p', { class: 'muted' }, 'No snapshots.'));
}

function formatSize(n) {
  if (!n) return '';
  const units = ['B', 'KB', 'MB', 'GB'];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return `${n.toFixed(i ? 1 : 0)} ${units[i]}`;
}

// ---------- logs ----------

function logsTab(p) {
  const services = Object.keys(state.detail?.describe?.services || { web: {}, db: {} });
  if (!services.includes(state.logService)) state.logService = 'web';
  const out = h('pre', { class: 'output logs-output' });
  const select = dropdown(services.map((s) => [s, s]), state.logService,
    (v) => { state.logService = v; startLogs(p, out); }, { 'aria-label': 'Service' });
  const view = h('div', { class: 'logs-tab' },
    h('div', { class: 'row' }, 'Service', select,
      h('button', { class: 'btn', onclick: () => startLogs(p, out) }, 'Reconnect'),
      h('button', { class: 'btn', onclick: () => clearOutput(out) }, 'Clear'),
      helpLink('users/usage/commands/#logs', 'ddev logs'),
      h('span', { class: 'muted shared-hint' }, 'The router and SSH agent logs are in ',
        h('button', { class: 'linkish link', type: 'button', onclick: showShared }, 'Shared services'), '.')),
    out);
  startLogs(p, out);
  return view;
}

function startLogs(p, out) {
  stopLogs();
  clearOutput(out);
  if (p.status !== 'running') {
    out.textContent = 'The project is not running.';
    return;
  }
  const es = new EventSource(`/api/projects/${encodeURIComponent(p.name)}/logs?service=${encodeURIComponent(state.logService)}`);
  state.logSource = es;
  es.addEventListener('lines', (ev) => appendOutput(out, JSON.parse(ev.data)));
  es.addEventListener('end', (ev) => {
    const { err } = JSON.parse(ev.data);
    appendOutput(out, [err ? `[log stream failed: ${err}]` : '[log stream ended]']);
    es.close();
  });
  es.addEventListener('error', () => es.close());
}

function stopLogs() {
  if (state.logSource) state.logSource.close();
  state.logSource = null;
}

// appendOutput adds lines to el, before the node `before` when given, which
// holds a line still being written, and follows the end only if the view
// was there. The lines may hold the color codes a terminal shows.
function appendOutput(el, lines, before = null) {
  const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 30;
  el.sgr ||= {};
  // A block per batch: the browser lays out only the new one, where one run
  // of text would be laid out whole on every batch (#9275).
  const chunk = h('span', { class: 'chunk' }, ...ansiNodes(lines.join('\n') + '\n', el.sgr));
  chunk.size = chunk.textContent.length;
  el.insertBefore(chunk, before);
  el.size = (el.size || 0) + chunk.size;
  if (el.size > maxOutput) {
    const cut = document.createRange();
    cut.setStart(el, 0);
    let n = el.firstChild;
    for (; n !== chunk && el.size > maxOutput / 2; n = n.nextSibling) el.size -= n.size ?? n.textContent.length;
    cut.setEndBefore(n);
    cut.deleteContents();
  }
  if (atBottom) el.scrollTop = el.scrollHeight;
}

// maxOutput is the most characters an output keeps; it then drops the
// oldest half, so the page stays responsive.
const maxOutput = 400000;

function clearOutput(el) {
  el.textContent = '';
  el.sgr = {};
  el.size = 0;
}

// ansiNodes turns text with SGR color codes into text nodes and styled
// spans. style is the style the text starts in, which it updates, so that
// a color can go on in the next lines, as in a terminal.
function ansiNodes(text, style) {
  const nodes = [];
  const add = (t) => {
    if (!t) return;
    const cls = [];
    if (style.fg !== undefined) cls.push('ansi-fg-' + style.fg);
    if (style.bg !== undefined) cls.push('ansi-bg-' + style.bg);
    for (const k of ['bold', 'dim', 'italic', 'underline']) if (style[k]) cls.push('ansi-' + k);
    if (!cls.length && !style.rgb) { nodes.push(document.createTextNode(t)); return; }
    const span = h('span', { class: cls.join(' ') }, t);
    // A 256-color or true color code has no theme color to follow.
    if (style.rgb) span.style.color = style.rgb;
    nodes.push(span);
  };
  const re = /\x1b\[([0-9;]*)m/g;
  let last = 0;
  let m;
  while ((m = re.exec(text))) {
    add(text.slice(last, m.index));
    sgrApply(style, m[1]);
    last = re.lastIndex;
  }
  add(text.slice(last));
  return nodes;
}

// sgrApply changes style by the parameters of one SGR code, such as "1;32".
function sgrApply(style, params) {
  const p = params === '' ? [0] : params.split(';').map(Number);
  for (let i = 0; i < p.length; i++) {
    const n = p[i];
    if (n === 0) {
      for (const k of Object.keys(style)) delete style[k];
    } else if (n === 1) style.bold = true;
    else if (n === 2) style.dim = true;
    else if (n === 3) style.italic = true;
    else if (n === 4) style.underline = true;
    else if (n === 22) style.bold = style.dim = false;
    else if (n === 23) style.italic = false;
    else if (n === 24) style.underline = false;
    else if (n >= 30 && n <= 37) [style.fg, style.rgb] = [n - 30, undefined];
    else if (n >= 90 && n <= 97) [style.fg, style.rgb] = [n - 82, undefined];
    else if (n === 39) [style.fg, style.rgb] = [undefined, undefined];
    else if (n >= 40 && n <= 47) style.bg = n - 40;
    else if (n >= 100 && n <= 107) style.bg = n - 92;
    else if (n === 49) style.bg = undefined;
    else if (n === 38 && p[i + 1] === 5) {
      const c = p[i + 2];
      [style.fg, style.rgb] = c < 16 ? [c, undefined] : [undefined, xterm256(c)];
      i += 2;
    } else if (n === 38 && p[i + 1] === 2) {
      [style.fg, style.rgb] = [undefined, `rgb(${p[i + 2]}, ${p[i + 3]}, ${p[i + 4]})`];
      i += 4;
    } else if (n === 48) {
      // Background colors beyond the 16 are rare in ddev's output.
      i += p[i + 1] === 5 ? 2 : p[i + 1] === 2 ? 4 : 0;
    }
  }
}

// xterm256 is the color of one of the 6x6x6 cube or the grays of the 256.
function xterm256(c) {
  if (c >= 232) {
    const v = 8 + (c - 232) * 10;
    return `rgb(${v}, ${v}, ${v})`;
  }
  c -= 16;
  const v = (x) => (x ? 55 + x * 40 : 0);
  return `rgb(${v(Math.floor(c / 36))}, ${v(Math.floor(c / 6) % 6)}, ${v(c % 6)})`;
}

// ---------- start page ----------

async function loadMessages() {
  try {
    const res = await fetch('/api/messages');
    if (!res.ok) throw new Error((await res.text()).trim());
    state.messages = await res.json();
  } catch {
    // An hourly reload that fails keeps what the page has.
    state.messages = state.messages || { tips: [], infos: [], warnings: [] };
  }
  renderNotices();
  renderDetail();
}

// A dismissed notice comes back after 20 hours, the interval at which
// `ddev start` shows notices again.
const NOTICE_SNOOZE = 20 * 3600e3;

// dismissedNotices maps each notice dismissed in the last 20 hours to when.
function dismissedNotices() {
  let all = {};
  try { all = JSON.parse(localStorage.getItem('ddev.dismissed-notices') || '{}'); } catch { /* none */ }
  const now = Date.now();
  return Object.fromEntries(Object.entries(all && typeof all === 'object' ? all : {})
    .filter(([, at]) => now - at < NOTICE_SNOOZE));
}

// renderNotices shows DDEV's info and warning notices on every page.
function renderNotices() {
  const m = state.messages || {};
  const dismissed = dismissedNotices();
  const notices = [...(m.warnings || []).map((n) => ['warn', n]), ...(m.infos || []).map((n) => ['info', n])]
    .filter(([, n]) => !(n.message in dismissed));
  $('notices').replaceChildren(...notices.map(([kind, n]) => h('div', { class: 'notice ' + kind, role: kind === 'warn' ? 'alert' : 'status' },
    h('div', {}, h('strong', {}, n.title || (kind === 'warn' ? 'Important warning' : 'Important message')), ' ', richText(n.message)),
    closeButton('Dismiss', () => {
      dismissed[n.message] = Date.now();
      try { localStorage.setItem('ddev.dismissed-notices', JSON.stringify(dismissed)); } catch { /* not kept */ }
      renderNotices();
    }))));
}

function greeting() {
  const hour = new Date().getHours();
  if (hour < 5) return 'Working late?';
  return hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening';
}

// rowActions are the buttons a sidebar row shows on hover in place of the
// project type. The keyboard has the project's toolbar and its context menu.
function rowActions(p, busy) {
  const up = isUp(p.status);
  const btn = (label, name, attrs) => h(attrs.href ? 'a' : 'button', {
    class: 'btn small icon-btn', title: label, 'aria-label': `${label} ${p.name}`, tabindex: '-1', ...attrs,
  }, icon(name));
  const act = (a) => () => projectAction(p, a);
  return h('span', { class: 'row-actions' },
    up && p.url ? btn('Open site', 'ext', { href: p.url, target: '_blank', rel: 'noopener noreferrer' }) : null,
    dockerDown() ? null : up ? btn('Stop', 'stop', { type: 'button', disabled: !!busy, onclick: act('stop') })
      : btn('Start', 'play', { type: 'button', disabled: !!busy, onclick: act('start') }));
}

// runningSummary names the running projects, each a link to it.
function runningSummary() {
  const up = state.projects.filter((p) => isUp(p.status));
  const count = state.projects.length;
  const projects = `${count} ${count === 1 ? 'project' : 'projects'}`;
  // Without Docker, whether any runs is unknown.
  if (dockerDown()) return projects + '.';
  const head = `${projects}, ${up.length} running`;
  if (!up.length) return head + '.';
  const max = 6;
  const names = up.slice(0, up.length > max ? max - 1 : max)
    .map((p) => h('button', { class: 'linkish', type: 'button', title: 'Show ' + p.name, onclick: () => selectProject(p.name) }, p.name));
  const rest = up.length - names.length;
  return [head + ': ', ...names.flatMap((n, i) => (i ? [', ', n] : [n])), rest ? ` and ${rest} more.` : '.'];
}

// sponsorLine says how far DDEV's sponsors are from the monthly goal, in the
// words `ddev start` uses once a day, which the sponsorship data sets.
function sponsorLine() {
  if (!state.messages) return h('p', { class: 'sponsor-line' }, '\u00a0');
  const s = state.messages.sponsorship;
  if (!s) return null;
  if (s.message) return h('p', { class: 'sponsor-line muted' }, richText(s.message));
  const money = (n) => '$' + Math.round(n).toLocaleString('en-US');
  const pct = s.goal ? Math.min(100, s.percent || (s.monthly / s.goal) * 100) : 0;
  const shown = pct.toLocaleString('en-US', { maximumFractionDigits: 1 });
  return h('p', { class: 'sponsor-line muted' },
    s.goal ? `DDEV has reached ${shown}% of its ${money(s.goal)} monthly sponsorship goal. ` : `DDEV's sponsors give ${money(s.monthly)} a month. `,
    h('a', { class: 'doc-link', href: SPONSOR, target: '_blank', rel: 'noopener noreferrer' }, 'Become a sponsor', icon('ext', 'ext')));
}

// fitNews shows only the blog posts that fit, at least one, so that in a
// short window the sponsorship line and the links below stay in view.
function fitNews() {
  const root = $('detail');
  const items = [...root.querySelectorAll('.news li')];
  items.forEach((li) => { li.hidden = false; });
  for (let i = items.length - 1; i > 0 && root.scrollHeight > root.clientHeight; i--) items[i].hidden = true;
}

function homeView() {
  const tips = state.messages ? state.messages.tips : [];
  const n = tips.length;
  const i = n ? ((state.tipIndex % n) + n) % n : 0;
  const tip = n ? tips[i] : null;
  const step = (d) => () => { state.tipIndex = i + d; renderDetail(); };
  const count = state.projects.length;
  const posts = state.news || [];
  const arrow = (label, d, cls) => h('button', { class: 'btn small icon-btn', type: 'button', title: label, 'aria-label': label, onclick: step(d) }, icon('chevron', cls));
  const ext = (href, label) => h('a', { class: 'doc-link', href, target: '_blank', rel: 'noopener noreferrer' }, label, icon('ext', 'ext'));
  requestAnimationFrame(fitNews);
  return h('div', { class: 'home' },
    h('div', { class: 'detail-head' }, h('div', {},
      h('h1', {}, greeting()),
      // Lines that wait for data hold a blank line, so nothing below moves.
      h('p', { class: 'muted summary' }, count ? runningSummary() : !state.loaded ? '\u00a0' : state.error ? '' : 'Add a project to get started.'))),
    count || state.error || !state.loaded ? null : h('p', {}, h('button', { class: 'btn primary', type: 'button', onclick: addProject }, icon('plus', 'lead'), 'Add project')),
    h('div', { class: 'card tip' },
      h('div', { class: 'card-head' }, h('h3', {}, tip && tip.title ? tip.title : 'Tip of the day'),
        n > 1 ? h('div', { class: 'tip-nav' },
          arrow('Previous tip', -1, 'left'),
          h('span', { class: 'muted' }, `${i + 1} of ${n}`),
          arrow('Next tip', 1, 'right')) : null),
      tip ? h('p', { class: 'tip-text' }, richText(tip.message))
        : h('p', { class: 'muted' }, state.messages ? 'No tips right now.' : 'Loading…')),
    posts.length || state.news === null ? h('div', { class: 'card' },
      h('div', { class: 'card-head' }, h('h3', {}, 'From the DDEV blog'), ext('https://ddev.com/blog/', 'All posts')),
      state.news === null ? h('ul', { class: 'news', 'aria-busy': 'true' }, Array.from({ length: maxNewsPosts }, () => h('li', {}, h('span', { class: 'meta news-pending' }, h('span', { class: 'badge' }, '\u00a0')))))
        : h('ul', { class: 'news' }, posts.map((post) => h('li', {},
        h('a', { href: post.link, target: '_blank', rel: 'noopener noreferrer', title: post.description || null }, post.title),
        h('span', { class: 'meta' }, h('span', { class: 'muted' }, post.date), post.category ? h('span', { class: 'badge' }, post.category) : null))))) : null,
    sponsorLine(),
    h('p', { class: 'home-links muted' },
      docLink('users/quickstart/', 'Quickstarts'), docLink('users/usage/faq/', 'FAQ'),
      docLink('users/usage/troubleshooting/', 'Troubleshooting'), ext('https://ddev.com/s/discord', 'Discord')));
}

// maxNewsPosts is how many posts the server sends, and so how many rows the
// blog card holds while it waits for them.
const maxNewsPosts = 5;

// newsRequested is whether the start page has shown, which is when the posts
// are first loaded: an app opened on a project needs none.
let newsRequested = false;

async function loadNews() {
  newsRequested = true;
  try {
    const res = await fetch('/api/news');
    state.news = res.ok ? (await res.json()).posts : [];
  } catch {
    state.news = [];
  }
  renderDetail();
}

// ---------- several projects ----------

// multiView acts on the picked projects at once, as `ddev start a b`.
function multiView() {
  const ps = state.picked.map((n) => state.projects.find((p) => p.name === n)).filter(Boolean);
  const up = ps.filter((p) => isUp(p.status));
  const down = ps.filter((p) => !isUp(p.status));
  const busy = dockerDown() || state.jobs.some((j) => !j.done && (j.project === '' || state.picked.includes(j.project)));
  const run = (action, list) => runJob('/api/actions/' + action, list.map((p) => ['project', p.name]));
  return h('div', {},
    h('div', { class: 'detail-head' },
      h('div', {},
        h('h1', {}, `${ps.length} ${ps.length === 1 ? 'project' : 'projects'} selected`),
        h('p', { class: 'muted' }, `${MOD}+click or Shift+click in the list to change the selection. Esc clears it.`)),
      closeButton('Clear the selection', clearPicks)),
    h('div', { class: 'toolbar' },
      h('button', { class: 'btn primary', type: 'button', disabled: busy || !down.length, onclick: () => run('start', down) }, icon('play', 'lead'), `Start ${down.length}`),
      h('button', { class: 'btn', type: 'button', disabled: busy || !up.length, onclick: () => run('stop', up) }, icon('stop', 'lead'), `Stop ${up.length}`),
      h('button', { class: 'btn', type: 'button', disabled: busy || !up.length, onclick: () => run('restart', up) }, `Restart ${up.length}`),
      h('span', { class: 'sep' }),
      h('button', { class: 'btn', type: 'button', onclick: clearPicks }, 'Clear selection')),
    h('table', { class: 'grid' },
      h('tr', {}, h('th', {}, 'Project'), h('th', {}, 'Status'), h('th', {}, 'Type'), h('th', {}, 'URL')),
      ps.map((p) => h('tr', {},
        h('td', {}, h('button', { class: 'linkish', type: 'button', onclick: () => selectProject(p.name) }, p.name)),
        h('td', {}, h('span', { class: 'dot before ' + statusClass(p.status) }), p.status),
        h('td', {}, p.type),
        h('td', {}, p.url && isUp(p.status) ? link(p.url) : '')))));
}

// ---------- shared services ----------

function showShared() {
  setView('shared');
  state.selected = '';
  renderProjects();
  renderDetail();
  loadShared();
}

async function loadShared() {
  try {
    const res = await fetch('/api/shared');
    if (!res.ok) throw new Error((await res.text()).trim());
    state.shared = await res.json();
  } catch (e) {
    state.shared = { error: e.message };
  }
  renderDetail();
}

function sharedCards() {
  const st = state.shared;
  if (!st) return h('div', { class: 'shared-cards' }, h('p', { class: 'muted' }, 'Loading…'));
  if (st.error) return h('div', { class: 'shared-cards' }, h('p', { class: 'muted' }, st.error));
  return h('div', { class: 'cards shared-cards' }, st.map((svc) => h('div', { class: 'card' },
    h('h3', {}, svc.label, helpLink(svc.docs, `the ${svc.label.toLowerCase()}`)),
    kv([
      ['Status', [h('span', { class: 'dot before ' + statusClass(svc.status) }), svc.status]],
      ['Image', svc.image],
      // `ddev ssh` reaches only a project's own containers.
      ['Shell', svc.status !== 'stopped' ? copyable(`docker exec -it ${svc.name} bash`) : undefined],
      ['Dashboard', svc.dashboard ? link(svc.dashboard, ['Open the Traefik dashboard', icon('ext', 'ext')]) : undefined],
    ]),
    svc.status === 'stopped' ? h('p', { class: 'muted' }, svc.name === 'ddev-router'
      ? 'It starts with the first project that uses it.'
      : 'It starts with the first project, unless global settings leave it out.') : null,
    svc.health && svc.status !== 'healthy' ? h('pre', { class: 'output small-output' }, svc.health) : null,
    svc.errors ? [h('p', { class: 'warn-text' }, 'Router configuration problems:'), h('pre', { class: 'output small-output' }, svc.errors)] : null)));
}

function sharedView() {
  const head = h('div', { class: 'detail-head' },
    h('div', {},
      h('h1', {}, 'Shared services'),
      h('p', { class: 'muted' }, 'Containers that all projects use. “ddev poweroff” stops them.')),
    closeButton('Back to the start page', goHome));
  const st = Array.isArray(state.shared) ? state.shared : [];
  const out = h('pre', { class: 'output logs-output' });
  const running = st.filter((svc) => svc.status !== 'stopped').map((svc) => [svc.name, svc.label]);
  if (!running.some(([n]) => n === state.sharedLog) && running.length) state.sharedLog = running[0][0];
  const view = h('div', { class: 'shared-view' }, head, sharedCards());
  if (running.length) {
    const pick = dropdown(running, state.sharedLog, (v) => { state.sharedLog = v; startSharedLogs(out); }, { 'aria-label': 'Logs of' });
    view.append(
      h('div', { class: 'row logs-head' }, h('h2', { class: 'section-title' }, 'Logs'), pick,
        h('button', { class: 'btn', type: 'button', onclick: () => startSharedLogs(out) }, 'Reconnect'),
        h('button', { class: 'btn', type: 'button', onclick: () => clearOutput(out) }, 'Clear')),
      out);
    startSharedLogs(out);
  }
  return view;
}

function startSharedLogs(out) {
  stopLogs();
  clearOutput(out);
  const es = new EventSource(`/api/shared/${encodeURIComponent(state.sharedLog)}/logs`);
  state.logSource = es;
  es.addEventListener('lines', (ev) => appendOutput(out, JSON.parse(ev.data)));
  es.addEventListener('end', (ev) => {
    const { err } = JSON.parse(ev.data);
    appendOutput(out, [err ? `[log stream failed: ${err}]` : '[log stream ended]']);
    es.close();
  });
  es.addEventListener('error', () => es.close());
}

// ---------- activity ----------

function setActivityOpen(open) {
  $('activity').classList.toggle('collapsed', !open);
  $('activity-toggle').setAttribute('aria-expanded', String(open));
}

function renderJobs() {
  const running = state.jobs.filter((j) => !j.done).length;
  $('activity-count').textContent = running ? String(running) : '';
  $('activity-clear').disabled = !state.jobs.some((j) => j.done);
  // A new job, even one started from the tray or another window, takes the
  // panel unless the job shown is still running.
  const current = state.jobs.find((j) => j.id === state.jobId);
  const latest = state.jobs.at(-1);
  if (latest && latest.id > state.jobId && (!current || current.done) && !state.seenJobs.has(latest.id) && !state.shownJobs.has(latest.id)) {
    showJob(latest.id, false);
    return;
  }
  const jobs = [...state.jobs].reverse();
  if (!jobs.length) {
    $('job-list').replaceChildren(h('li', { class: 'empty' }, 'Actions you run, such as Start, show their output here.'));
  } else $('job-list').replaceChildren(...jobs.map((j) => h('li', {
    class: j.id === state.jobId ? 'selected' : '',
    onclick: () => showJob(j.id, false),
    title: j.err || '',
  },
  h('span', { class: 'dot ' + (!j.done ? 'busy' : j.err ? 'bad' : 'running') }),
  // The row may cut the title short.
  h('span', { class: 'job-name', title: j.title }, j.title),
  h('span', { class: 'when' }, new Date(j.started).toLocaleTimeString()),
  // A running action has nothing to remove yet, but keeps the space.
  h('button', {
    class: 'close-btn small i-x',
    'aria-label': `Remove ${j.title} from the list`,
    title: 'Remove from the list',
    disabled: !j.done,
    onclick: (e) => {
      e.stopPropagation();
      removeJob(j.id);
    },
  }))));
  if (current) renderJobTitle(current);
  for (const j of state.jobs) {
    if (j.done && !state.seenJobs.has(j.id)) {
      state.seenJobs.add(j.id);
      if (j.err) toast(`${j.title} failed: ${j.err}`, true);
      if (jobTouches(j, state.selected)) loadDetail();
    }
    if (!j.done) state.seenJobs.delete(j.id);
  }
  for (const [id, run] of state.afterJob) {
    const j = state.jobs.find((x) => x.id === id);
    if (!j || j.err) state.afterJob.delete(id);
    else if (j.done && run(j) !== false) state.afterJob.delete(id);
  }
}

// afterJob runs run when job succeeds. job is null when it did not start.
function afterJob(job, run) {
  if (job) state.afterJob.set(job.id, run);
}

async function removeJob(id) {
  try {
    await post(`/api/jobs/${id}/remove`);
    if (state.jobId === id) clearJobView();
  } catch (err) {
    toast(err.message, true);
  }
}

function renderJobTitle(j) {
  const [label, cls] = !j.done ? ['running', 'warn'] : j.err ? ['failed', 'bad'] : ['done', 'ok'];
  $('activity-title').replaceChildren(h('span', { class: 'job-title', title: j.title }, j.title), ' ', h('span', { class: 'pill ' + cls }, label));
}

function clearJobView() {
  if (state.jobSource) state.jobSource.close();
  state.jobId = 0;
  $('activity-title').replaceChildren();
  clearOutput($('job-output'));
}

function showJob(id, open) {
  state.jobId = id;
  state.shownJobs.add(id);
  if (open) setActivityOpen(true);
  if (state.jobSource) state.jobSource.close();
  const out = $('job-output');
  clearOutput(out);
  const job = state.jobs.find((j) => j.id === id);
  if (job) renderJobTitle(job); else $('activity-title').replaceChildren();
  const es = new EventSource('/api/jobs/' + id);
  state.jobSource = es;
  // ddev writes some lines a piece at a time, such as the dots while it waits.
  // The line keeps a copy of the style, which the full line then changes.
  const partial = h('span');
  out.append(partial);
  es.addEventListener('lines', (ev) => {
    partial.replaceChildren();
    appendOutput(out, JSON.parse(ev.data), partial);
  });
  es.addEventListener('partial', (ev) => {
    const atBottom = out.scrollHeight - out.scrollTop - out.clientHeight < 30;
    partial.replaceChildren(...ansiNodes(JSON.parse(ev.data), { ...out.sgr }));
    if (atBottom) out.scrollTop = out.scrollHeight;
  });
  es.addEventListener('end', (ev) => {
    const { err } = JSON.parse(ev.data);
    partial.replaceChildren();
    out.sgr = {};
    appendOutput(out, [err ? `\n\x1b[31m✗ Failed: ${err}\x1b[0m` : '\n\x1b[32m✓ Done\x1b[0m'], partial);
    es.close();
    // The next status, which reloads the project list first, can take
    // seconds, so the job shows as done now.
    state.endedJobs.set(id, err || '');
    const j = state.jobs.find((x) => x.id === id);
    if (j && !j.done) {
      markEnded(state.jobs);
      renderJobs();
      renderProjects();
      renderDetail();
    }
  });
  es.addEventListener('error', () => es.close());
  renderJobs();
}

// markEnded marks the jobs whose output ended as done, also in a status
// that was read before they ended.
function markEnded(jobs) {
  for (const j of jobs) {
    if (!j.done && state.endedJobs.has(j.id)) [j.done, j.err] = [true, state.endedJobs.get(j.id)];
  }
}

// isUp is whether a project's containers run, healthy or not.
function isUp(status) {
  return status === 'running' || status === 'unhealthy' || status.startsWith('starting');
}

// ---------- fuzzy filter ----------

// fuzzyMatch scores pattern against str as `ddev tui`'s filter does
// (github.com/sahilm/fuzzy): the pattern's letters in order, with bonuses at
// the start, after a separator, at a camelCase hump, and next to the last
// match. It returns null when str lacks a letter, else the score and the
// code point index of each matched letter.
function fuzzyMatch(pattern, str) {
  const p = [...pattern];
  const s = [...str];
  const eq = (a, b) => a !== undefined && b !== undefined && a.toLowerCase() === b.toLowerCase();
  const isLower = (c) => c !== undefined && c !== c.toUpperCase();
  const isUpper = (c) => c !== c.toLowerCase();
  const idx = [];
  let total = 0, best = -1, bestAt = -1, adjacent = 0, last;
  for (let j = 0; j < s.length && idx.length < p.length; j++) {
    const c = s[j];
    if (eq(c, p[idx.length])) {
      let score = j === 0 ? 10 : 0;
      if (isLower(last) && isUpper(c)) score += 20;
      if (j > 0 && '/-_ .\\'.includes(last)) score += 20;
      if (idx.length && idx[idx.length - 1] === j - 1) {
        const bonus = adjacent * 2 + 5;
        score += bonus;
        adjacent += bonus;
      }
      if (score > best) [best, bestAt] = [score, j];
    }
    // The best place for this letter is settled once the next letter of
    // the pattern comes up, or the string ends.
    if (bestAt >= 0 && (j === s.length - 1 || eq(p[idx.length + 1], s[j + 1]))) {
      if (!idx.length) best += Math.max(bestAt * -5, -15);
      total += best;
      idx.push(bestAt);
      [best, bestAt] = [-1, -1];
    }
    last = c;
  }
  return idx.length === p.length ? { score: total + idx.length - s.length, idx } : null;
}

// fuzzyFilter returns the items that match term as [{item, idx}], best
// first, with idx the matched letters of the label, which holds the key. As
// in `ddev tui`, items whose key starts with or contains term come first;
// then those with a field that contains it; then those whose key holds term
// with a typo or two, the shorter first; then the other matches.
function fuzzyFilter(term, items, key, { label = key, fields = () => [] } = {}) {
  term = term.trim();
  if (!term) return items.map((item) => ({ item, idx: [] }));
  const t = term.toLowerCase();
  const typos = Math.floor([...t].length / 4);
  return items.map((item) => {
    const k = key(item);
    const shown = label(item);
    const lk = k.toLowerCase();
    const d = typoDistance(t, lk);
    const near = d <= typos ? d : Infinity;
    const at = [...shown.slice(0, Math.max(0, shown.indexOf(k)))].length;
    let m = fuzzyMatch(term, k) || (near < Infinity && typoMatch(term, k));
    const onKey = !!m;
    if (m) {
      m = { score: m.score, idx: m.idx.map((i) => i + at) };
    } else {
      // Each field matches on its own: letters from several, such as the
      // r of "laravel" and the s of "stopped", match nearly anything.
      for (const f of fields(item)) {
        const fm = f && fuzzyMatch(term, f);
        if (fm && (!m || fm.score > m.score)) m = { score: fm.score, idx: f === shown ? fm.idx : [] };
      }
    }
    if (!m) return null;
    const inField = fields(item).some((f) => f && f.toLowerCase().includes(t));
    const rank = lk.startsWith(t) ? 3 : lk.includes(t) ? 2 : inField ? 1 : 0;
    return { item, idx: m.idx, rank, near, onKey, len: lk.length, score: m.score };
  }).filter(Boolean).sort((a, b) => b.rank - a.rank || a.near - b.near ||
    (a.near < Infinity ? a.len - b.len : 0) || b.onKey - a.onKey || b.score - a.score);
}

// typoDistance is how many edits, a swap of two neighbors counting as
// one, make pattern a part of str.
function typoDistance(pattern, str) {
  const p = [...pattern];
  const s = [...str];
  // rows[i][j] is the distance of p[:i] to a part of s that ends at j.
  const rows = [new Array(s.length + 1).fill(0)];
  for (let i = 1; i <= p.length; i++) {
    const row = [i];
    for (let j = 1; j <= s.length; j++) {
      row[j] = Math.min(rows[i - 1][j] + 1, row[j - 1] + 1, rows[i - 1][j - 1] + (p[i - 1] === s[j - 1] ? 0 : 1));
      if (i > 1 && j > 1 && p[i - 1] === s[j - 2] && p[i - 2] === s[j - 1]) row[j] = Math.min(row[j], rows[i - 2][j - 2] + 1);
    }
    rows.push(row);
  }
  return Math.min(...rows[p.length]);
}

// typoMatch finds the letters of str that pattern matches in order, for a
// match that typoDistance found. The score is their number.
function typoMatch(pattern, str) {
  const p = [...pattern.toLowerCase()];
  const s = [...str.toLowerCase()];
  // lcs[i][j] is the longest common subsequence of p[i:] and s[j:].
  const lcs = Array.from({ length: p.length + 1 }, () => new Array(s.length + 1).fill(0));
  for (let i = p.length - 1; i >= 0; i--) {
    for (let j = s.length - 1; j >= 0; j--) {
      lcs[i][j] = p[i] === s[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
    }
  }
  const idx = [];
  for (let i = 0, j = 0; i < p.length && j < s.length;) {
    if (p[i] === s[j]) { idx.push(j); i++; j++; } else if (lcs[i + 1][j] >= lcs[i][j + 1]) i++; else j++;
  }
  return { score: lcs[0][0], idx };
}

// highlight marks the letters of text at the code point indexes idx.
function highlight(text, idx) {
  if (!idx.length) return text;
  const marked = new Set(idx);
  return h('span', {}, [...text].map((c, i) => (marked.has(i) ? h('mark', {}, c) : c)));
}

// ---------- menus ----------

let menuClose = null;
// menuAnchor is the element whose menu is open, which closes it again.
let menuAnchor = null;

// openMenu shows items below an anchor element, or at a point {x, y}. An
// item is {label, run, disabled, danger, checked}; null is a separator.
// With keepFocus the anchor, such as a text field, keeps the focus until
// the arrow keys move into the menu.
function openMenu(at, items, { keepFocus } = {}) {
  if (menuClose) menuClose();
  const opener = document.activeElement;
  const radio = items.some((it) => it && it.checked !== undefined);
  const menu = h('div', { class: 'menu', role: radio ? 'listbox' : 'menu' }, items.map((it) => (it === null
    ? h('div', { class: 'menu-sep', role: 'separator' })
    : h('button', {
      type: 'button',
      class: 'menu-item' + (it.danger ? ' danger' : '') + (it.checked ? ' checked' : ''),
      role: radio ? 'option' : 'menuitem',
      'aria-selected': radio ? String(!!it.checked) : null,
      title: it.title,
      disabled: it.disabled,
      onclick: () => { close(); it.run(); },
    }, it.label))));
  // A modal dialog is drawn above everything outside it.
  ((at instanceof Element && at.closest('dialog')) || document.body).append(menu);
  const box = at instanceof Element ? at.getBoundingClientRect() : null;
  if (box) menu.style.minWidth = box.width + 'px';
  const x = box ? box.left : at.x;
  const y = box ? box.bottom + 2 : at.y;
  const hgt = menu.offsetHeight;
  menu.style.left = Math.max(4, Math.min(x, innerWidth - menu.offsetWidth - 4)) + 'px';
  // Below, unless it doesn't fit there and there's more room above.
  const top = box ? box.top - 2 : y;
  const below = innerHeight - y - 4;
  const above = top - 4;
  const up = hgt > below && above > below;
  menu.style.maxHeight = Math.min(up ? above : below, 420) + 'px';
  menu.style.top = (up ? top - Math.min(hgt, above) : y) + 'px';
  const buttons = [...menu.querySelectorAll('button:not(:disabled)')];
  if (!keepFocus) (menu.querySelector('.checked:not(:disabled)') || buttons[0])?.focus();
  const onKey = (e) => {
    if (e.key === 'Escape') { e.preventDefault(); close(); opener?.focus(); return; }
    if (e.key === 'Tab' || (keepFocus && e.key === 'Enter' && document.activeElement === opener)) { close(); return; }
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step) return;
    e.preventDefault();
    const i = buttons.indexOf(document.activeElement);
    buttons[(i + step + buttons.length) % buttons.length]?.focus();
  };
  const onDown = (e) => { if (!menu.contains(e.target) && !(menuAnchor && menuAnchor.contains(e.target))) close(); };
  function close() {
    menu.remove();
    document.removeEventListener('keydown', onKey, true);
    document.removeEventListener('mousedown', onDown, true);
    removeEventListener('blur', close);
    removeEventListener('resize', close);
    menuClose = null;
    menuAnchor = null;
  }
  document.addEventListener('keydown', onKey, true);
  document.addEventListener('mousedown', onDown, true);
  addEventListener('blur', close);
  addEventListener('resize', close);
  menuClose = close;
  menuAnchor = at instanceof Element ? at : null;
}

// dropdown replaces <select>, whose list WebKitGTK draws in the GTK theme
// instead of the page's. options are [value, label] pairs; the button's
// value is the chosen one.
function dropdown(options, value, onchange, attrs) {
  const label = h('span');
  const btn = h('button', { type: 'button', class: 'dropdown i-chevron', 'aria-haspopup': 'listbox', ...attrs }, label);
  const set = (v) => {
    btn.value = v;
    label.textContent = (options.find(([o]) => o === v) || options[0] || ['', ''])[1];
  };
  set(value);
  btn.addEventListener('click', () => (menuAnchor === btn ? menuClose() : openMenu(btn, options.map(([v, l]) => ({
    label: l,
    checked: v === btn.value,
    run: () => { set(v); btn.focus(); if (onchange) onchange(v); },
  })))));
  btn.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); btn.click(); }
  });
  return btn;
}

// ---------- dialogs ----------

// openDialog shows a modal dialog and resolves to whether OK was chosen.
// With info it has only the OK button, and is wider. onOk, when given, runs
// on OK; an error it returns shows in the dialog, which stays open.
function openDialog(title, body, okLabel, danger, info = false, onOk = null) {
  const dlg = $('dialog');
  $('dialog-title').textContent = title;
  const error = h('p', { class: 'dialog-error', role: 'alert', hidden: true });
  $('dialog-body').replaceChildren(...[].concat(body), error);
  const ok = $('dialog-ok');
  ok.textContent = okLabel || 'OK';
  ok.className = 'btn ' + (danger ? 'danger' : 'primary');
  $('dialog-cancel').hidden = info;
  dlg.classList.toggle('info', info);
  dlg.showModal();
  // Resolved from the form's own events: the dialog's close event comes
  // late or not at all in some embedded browsers.
  return new Promise((resolve) => {
    const finish = (result) => {
      $('dialog-form').onsubmit = null;
      $('dialog-cancel').onclick = null;
      dlg.oncancel = null;
      if (dlg.open) dlg.close();
      resolve(result);
    };
    $('dialog-form').onsubmit = async (e) => {
      e.preventDefault();
      if (!onOk) { finish(true); return; }
      ok.disabled = true;
      const err = await onOk();
      ok.disabled = false;
      if (!dlg.open) return;
      if (!err) { finish(true); return; }
      error.textContent = err;
      error.hidden = false;
    };
    $('dialog-cancel').onclick = () => finish(false);
    dlg.oncancel = (e) => { e.preventDefault(); finish(false); };
  });
}

// showAbout shows the versions and the license, and `ddev version -j`,
// which a bug report asks for.
async function showAbout() {
  if ($('dialog').open) return;
  const details = h('div', {}, h('p', { class: 'muted' }, 'Loading…'));
  const closed = openDialog('About DDEV', [
    h('div', { class: 'about-head' }, h('img', { src: 'favicon.svg', alt: '', class: 'about-logo' }),
      h('div', { class: 'lines' }, h('strong', {}, 'DDEV'), h('div', { class: 'muted' }, state.desktop ? 'Experimental GUI app' : 'Experimental web UI'))),
    details,
  ], 'Close', false, true);
  try {
    const res = await fetch('/api/version');
    if (!res.ok) throw new Error((await res.text()).trim() || res.statusText);
    const a = await res.json();
    const v = a.version || {};
    const json = JSON.stringify(v, null, 2);
    // The app only shows what this ddev serves, so differing versions
    // are allowed, but they explain an app that looks out of date.
    const mismatch = a.app && v['DDEV version'] && a.app !== v['DDEV version'];
    details.replaceChildren(...[
      kv([
        ['GUI app', a.app && a.app_path ? h('span', {}, a.app, h('span', { class: 'muted' }, ' at '), copyable(a.app_path)) : a.app],
        ['DDEV', v['DDEV version']],
        ['ddev', a.binary && copyable(a.binary)],
        ['License', link('https://github.com/ddev/ddev/blob/main/LICENSE', 'Apache License 2.0')],
        ['Website', link('https://ddev.com', 'ddev.com')],
        ['Sponsor', link(SPONSOR, 'ddev.com/sponsor')],
      ]),
      mismatch ? h('p', { class: 'muted about-note' }, `The GUI app and ddev are different versions. The window shows what ddev ${v['DDEV version']} serves, so this is usually fine; install both from the same release to match them.`) : null,
      h('div', { class: 'section-head' }, h('h3', {}, 'ddev version'),
        h('button', {
          class: 'btn small',
          type: 'button',
          onclick: () => navigator.clipboard.writeText(json).then(() => toast('Copied ddev version'), () => toast('Copy failed', true)),
        }, 'Copy as JSON')),
      a.error ? h('p', { class: 'muted' }, a.error) : null,
      h('details', { class: 'about-version' }, h('summary', {}, 'Show all'), kv(Object.keys(v).sort().map((k) => [k, v[k]]))),
    ].filter(Boolean));
  } catch (e) {
    details.replaceChildren(h('p', { class: 'muted' }, 'Unable to read the version: ' + e.message));
  }
  await closed;
}

function confirmDialog(title, text, okLabel) {
  return openDialog(title, h('p', {}, text), okLabel, true);
}

async function confirmDelete(p) {
  const omit = h('input', { type: 'checkbox', id: 'omit-snapshot' });
  const ok = await openDialog(`Delete ${p.name}?`, [
    h('p', {}, 'This removes the project’s containers and database and unregisters it. The project files are not touched.'),
    h('label', { class: 'switch' }, omit, 'Skip the database snapshot'),
  ], 'Delete', true);
  if (!ok) return;
  await runJob('/api/projects/' + encodeURIComponent(p.name) + '/actions/delete', { omit_snapshot: omit.checked ? 'true' : 'false' });
}

async function addProject() {
  if (!state.types) {
    state.types = await fetch('/api/project-types').then((r) => r.json()).catch(() => []);
  }
  const dir = h('input', { type: 'text', id: 'f-dir', placeholder: 'Full path to the project directory', required: true, ...NO_AUTO });
  const type = dropdown([['', 'detect automatically'], ...state.types.map((t) => [t, t])], '', null, { id: 'f-type', 'aria-labelledby': 'f-type-label' });
  const name = h('input', { type: 'text', id: 'f-name', placeholder: 'defaults to the directory name', ...NO_AUTO });
  const docroot = h('input', { type: 'text', id: 'f-docroot', placeholder: 'e.g. web or public', ...NO_AUTO });
  const field = (label, input, hint) => h('div', { class: 'field' },
    h('label', input.classList.contains('dropdown') ? { id: input.id + '-label' } : { for: input.id }, label),
    input, hint ? h('span', { class: 'hint' }, hint) : null);
  // A refused directory or name shows in the dialog, which keeps what was
  // typed.
  let job = null;
  const ok = await openDialog('Add project', [
    field('Project directory', dir, 'An existing directory. This runs “ddev config” there.'),
    field('Project type', type),
    field('Project name', name),
    field('Docroot', docroot),
  ], 'Configure', false, false, async () => {
    try {
      job = await post('/api/projects', { dir: dir.value, type: type.value, name: name.value, docroot: docroot.value });
      return '';
    } catch (e) {
      return e.message;
    }
  });
  if (!ok || !job) return;
  showJob(job.id, true);
  const from = viewKey();
  afterJob(job, (j) => {
    // The project shows in the status after ddev config ends, not always in
    // the same one. It is selected unless the user went elsewhere meanwhile.
    const p = state.projects.find((x) => x.name === j.project || x.approot === dir.value.trim());
    if (!p) return false;
    if (viewKey() === from) showTarget('project=' + encodeURIComponent(p.name));
    return true;
  });
}

function viewKey() {
  return state.view + ':' + state.selected;
}

// ---------- keyboard ----------

// sidebarItems are what the arrow keys move between: the start page, the
// shared services, and the listed projects.
function sidebarItems() {
  return [
    { el: $('nav-home'), go: goHome, current: state.view === 'home' },
    { el: $('nav-shared'), go: showShared, current: state.view === 'shared' },
    ...shownProjects().map((p) => ({
      el: () => $('project-list').querySelector(`li[data-name="${CSS.escape(p.name)}"]`),
      go: () => selectProject(p.name),
      current: state.view === 'project' && state.selected === p.name,
      project: p,
    })),
  ];
}

function focusSidebarItem() {
  const item = sidebarItems().find((it) => it.current);
  const el = item && (typeof item.el === 'function' ? item.el() : item.el);
  if (el) el.focus();
}

function restoreLatest(p) {
  confirmDialog('Restore the latest snapshot?', `This replaces the current database of ${p.name}.`, 'Restore')
    .then((ok) => ok && projectAction(p, 'restore', { snapshot: '' }));
}

function refresh() {
  loadDetail();
  if (state.view === 'shared') loadShared();
}

function onKeyDown(e) {
  if (e.defaultPrevented || menuClose || $('dialog').open) return;
  const el = document.activeElement;
  const typing = el && el.closest && el.closest('input, textarea, [contenteditable]');
  if (typing || e.ctrlKey || e.metaKey || e.altKey) return;
  const inSidebar = el === document.body || (el && el.closest && el.closest('.sidebar'));
  if (e.key === '/') {
    e.preventDefault();
    $('filter').focus();
  } else if (e.key === 'Escape' && ['shared', 'multi'].includes(state.view)) {
    e.preventDefault();
    (state.view === 'shared' ? goHome : clearPicks)();
  } else if (inSidebar && ['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) {
    e.preventDefault();
    const items = sidebarItems();
    const i = items.findIndex((it) => it.current);
    const next = { ArrowDown: Math.min(i + 1, items.length - 1), ArrowUp: Math.max(i - 1, 0), Home: 0, End: items.length - 1 }[e.key];
    if (next !== i && items[next]) items[next].go();
    focusSidebarItem();
  } else if (inSidebar && (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) && state.view === 'project') {
    const p = selectedProject();
    const li = p && $('project-list').querySelector('li.selected');
    if (!li) return;
    e.preventDefault();
    const box = li.getBoundingClientRect();
    projectMenu(p, box.left + 24, box.bottom);
  }
}

// ---------- startup ----------

// showTarget shows what target names, as a link such as #project=d11 or
// #about does, or the GUI app's tray through the status stream. It returns
// whether it named anything. stop-all and poweroff ask first, like their
// buttons.
function showTarget(target) {
  const about = /(?:^|&)about(?:&|$)/.test(target);
  const m = /(?:^|&)project=([^&]+)/.exec(target);
  const action = /(?:^|&)(stop-all|poweroff)(?:&|$)/.exec(target);
  if (m) {
    if (state.show !== 'all') { state.show = 'all'; localStorage.setItem('ddev.show', 'all'); }
    selectProject(decodeURIComponent(m[1].replace(/\+/g, ' ')));
    renderProjects();
  }
  if (about) showAbout();
  if (action) $('btn-' + action[1]).click();
  return about || !!m || !!action;
}

function init() {
  $('filter').addEventListener('input', (e) => { state.filter = e.target.value; renderProjects(); selectShown(); });
  document.addEventListener('keydown', onKeyDown);
  $('filter').addEventListener('keydown', (e) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      e.target.value = '';
      state.filter = '';
      renderProjects();
      e.target.blur();
    } else if (e.key === 'ArrowDown' || e.key === 'Enter') {
      e.preventDefault();
      const first = shownProjects()[0];
      if (first) { selectProject(first.name); focusSidebarItem(); }
    }
  });
  // The whole header opens and closes the panel, except its other buttons.
  $('activity-head').addEventListener('click', (e) => {
    const b = e.target.closest('button');
    if (b && b.id !== 'activity-toggle') return;
    setActivityOpen($('activity').classList.contains('collapsed'));
  });
  $('activity-clear').addEventListener('click', async () => {
    try {
      const shown = state.jobs.find((j) => j.id === state.jobId);
      await post('/api/jobs/clear');
      if (!shown || shown.done) clearJobView();
    } catch (err) {
      toast(err.message, true);
    }
  });
  // A resized window, or the Activity panel, changes the page's height.
  // In the next frame: a layout change in the callback itself is a page
  // error, "ResizeObserver loop completed with undelivered notifications".
  new ResizeObserver(() => requestAnimationFrame(fitNews)).observe($('detail'));
  $('brand').addEventListener('click', goHome);
  $('nav-home').addEventListener('click', goHome);
  $('nav-shared').addEventListener('click', showShared);
  $('status').addEventListener('click', () => {
    // The pill names a failing SSH agent; its logs say why.
    if (state.sshAgent && !['healthy', 'stopped', 'disabled'].includes(state.sshAgent) && state.router === 'healthy') state.sharedLog = 'ddev-ssh-agent';
    showShared();
  });
  $('btn-add').addEventListener('click', addProject);
  const more = $('btn-more');
  more.addEventListener('click', () => (menuAnchor === more ? menuClose() : openMenu(more, [
    { label: 'Refresh', run: refresh },
    { label: 'DDEV docs', run: () => openURL(DOCS) },
    { label: 'Sponsor DDEV', run: () => openURL(SPONSOR) },
    null,
    { label: 'About DDEV', run: showAbout },
    // A browser tab has no app to quit.
    ...(state.desktop ? [{ label: 'Quit DDEV app', run: () => post('/api/show', { target: 'quit' }).catch((err) => toast(err.message, true)) }] : []),
  ])));
  $('btn-start-all').addEventListener('click', () => runJob('/api/actions/start-all'));
  $('btn-stop-all').addEventListener('click', async () => {
    if (await confirmDialog('Stop all projects?', 'Every running DDEV project will be stopped.', 'Stop all')) runJob('/api/actions/stop-all');
  });
  $('btn-poweroff').addEventListener('click', async () => {
    if (await confirmDialog('Power off DDEV?', 'This stops all projects and DDEV’s shared containers.', 'Power off')) runJob('/api/actions/poweroff');
  });
  // A desktop webview opens no new windows, so the server opens the link.
  document.addEventListener('click', (e) => {
    const a = e.target.closest && e.target.closest('a[target="_blank"]');
    if (!state.desktop || !a || !/^https?:/.test(a.href)) return;
    e.preventDefault();
    openURL(a.href);
  });
  // A browser shows where a link goes; the app's window doesn't, so the page
  // does, at the bottom left.
  const preview = h('div', { id: 'link-preview', class: 'link-preview', hidden: true });
  document.body.append(preview);
  document.addEventListener('mouseover', (e) => {
    const a = state.desktop && e.target.closest && e.target.closest('a[href^="http"]');
    preview.hidden = !a;
    if (a) preview.textContent = a.href;
  });
  // The app shows the page's menu for links and selected text. WebKit's own
  // would offer Back and Reload, and look different. Text fields keep it,
  // since a page cannot paste.
  document.addEventListener('contextmenu', (e) => {
    if (!state.desktop || e.defaultPrevented) return;
    if (e.target.closest && e.target.closest('input, textarea, [contenteditable]')) return;
    e.preventDefault();
    const a = e.target.closest && e.target.closest('a[href^="http"]');
    // WebKit on macOS selects the text under a right-click, which on a
    // link is the link's own text, not a selection of the user's.
    let selected = String(getSelection()).trim();
    if (a && a.textContent.includes(selected)) selected = '';
    const items = [];
    if (selected) items.push({ label: 'Copy', run: () => navigator.clipboard.writeText(selected).catch(() => toast('Copy failed', true)) });
    if (a) items.push({ label: 'Open link', run: () => openURL(a.href) }, { label: 'Copy link address', run: () => copy(a.href) });
    if (items.length) openMenu({ x: e.clientX, y: e.clientY }, items);
  });
  const fromHash = () => {
    // Only a project stays in the address, so that a link to About or
    // Stop all works again later.
    if (showTarget(location.hash.slice(1))) syncHash();
  };
  window.addEventListener('hashchange', fromHash);
  // A change made in a terminal, such as `ddev xhgui on`, leaves the status
  // alone, so the project shown is reloaded when the window is back.
  window.addEventListener('focus', () => {
    if (state.view === 'project' && Date.now() - detailLoaded > 3000) loadDetail();
  });
  fromHash();
  connectEvents();
  loadMessages();
  setInterval(() => {
    loadMessages();
    if (newsRequested) loadNews();
  }, 3600e3);
  renderJobs();
}

init();
