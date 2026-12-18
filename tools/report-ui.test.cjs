const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const script = fs.readFileSync(path.join(__dirname, '../internal/report/dashboard.js'), 'utf8');

function storage() {
  const values = new Map();
  return { getItem: key => values.get(key) ?? null, setItem: (key, value) => values.set(key, value) };
}

function element(properties = {}) {
  return {
    dataset: {}, handlers: {}, attributes: {}, hidden: false,
    addEventListener(type, handler) { this.handlers[type] = handler; },
    getAttribute(name) { return this.attributes[name]; },
    setAttribute(name, value) { this.attributes[name] = value; },
    removeAttribute(name) { delete this.attributes[name]; },
    matches() { return false; },
    ...properties,
  };
}

function page({ denied = false, session = storage(), local = storage(), pathname = '/report.html', live = true } = {}) {
  const filters = ['all', 'critical', 'warn', 'info'].map(filter => element({ dataset: { filter } }));
  const findings = ['Temperature', 'Integrità compromessa', 'Historical CRC counter'].map((textContent, index) => ({
    dataset: { severity: ['critical', 'warn', 'info'][index] },
    id: 'finding-' + (index + 1), textContent, hidden: false,
    scrollIntoView() { this.scrolled = true; },
  }));
  const navigation = ['#overview', '#findings'].map(href => element({ attributes: { href } }));
  const byId = {
    theme: element(), print: element(), 'finding-controls': element({ hidden: true }),
    'finding-search': element({ value: '' }), 'no-matches': element({ hidden: true }),
    'live-status': live ? element({ dataset: { running: 'Running', paused: 'Paused', reading: 'Reading' } }) : null,
    refresh: live ? element({ dataset: { resume: 'Resume', pause: 'Pause' } }) : null,
  };
  const details = [element({ open: false }), element({ open: false })];
  const toolbar = { hidden: true };
  const root = { dataset: { theme: 'light' } };
  const timers = new Map();
  let nextTimer = 0;
  const window = element({ scrollTo() {}, scrollY: 500, print() {} });
  for (const [name, value] of [['localStorage', local], ['sessionStorage', session]]) {
    Object.defineProperty(window, name, { get() {
      if (denied) throw new Error('Storage denied');
      return value;
    } });
  }
  const document = element({
    body: { dataset: { refreshSeconds: live ? '3' : '0' } },
    documentElement: root,
    getElementById: id => byId[id] ?? null,
    querySelector: selector => selector === '.toolbar' ? toolbar : null,
    querySelectorAll: selector => ({ '.filter': filters, '.finding': findings, '.navigation a': navigation, details })[selector],
  });
  const location = { pathname, hash: '', reload() {} };
  vm.runInNewContext(script, {
    window, document, location,
    setTimeout: (handler, delay) => { const id = ++nextTimer; timers.set(id, { handler, delay }); return id; },
    clearTimeout: id => timers.delete(id),
  });
  return { filters, findings, theme: byId.theme, refresh: byId.refresh, noMatches: byId['no-matches'],
    liveStatus: byId['live-status'],
    search: byId['finding-search'], root, window, document, details, location, navigation, timers, toolbar };
}

test('theme, filters and live refresh still work when storage is denied', () => {
  const p = page({ denied: true });
  p.theme.handlers.click();
  assert.equal(p.root.dataset.theme, 'dark');
  assert.equal(p.theme.attributes['aria-pressed'], 'true');
  p.filters[1].handlers.click();
  assert.deepEqual(p.findings.map(f => f.hidden), [false, true, true]);
  assert.equal(p.filters[1].attributes['aria-pressed'], 'true');
  assert.equal(p.toolbar.hidden, false);
  assert.equal(p.timers.size, 1);
  assert.doesNotThrow(() => p.window.handlers.beforeunload());
});

test('search is accent-insensitive and combines with severity', () => {
  const p = page();
  p.search.value = 'integrita';
  p.search.handlers.input();
  assert.deepEqual(p.findings.map(f => f.hidden), [true, false, true]);
  p.filters[1].handlers.click();
  assert.ok(p.findings.every(f => f.hidden));
  assert.equal(p.noMatches.hidden, false);
  p.filters[2].handlers.click();
  assert.equal(p.noMatches.hidden, true);
});

test('following a finding anchor restores visibility and updates navigation', () => {
  const p = page();
  p.filters[3].handlers.click();
  p.location.hash = '#finding-1';
  p.window.handlers.hashchange();
  assert.equal(p.findings[0].hidden, false);
  assert.equal(p.findings[0].scrolled, true);
  assert.equal(p.navigation[1].attributes['aria-current'], 'location');
  assert.equal(p.navigation[0].attributes['aria-current'], undefined);
});

test('live reload restores search and filters within the same report only', () => {
  const session = storage();
  const first = page({ session });
  first.filters[2].handlers.click();
  first.search.value = 'integrita';
  first.search.handlers.input();
  const reloaded = page({ session });
  assert.equal(reloaded.search.value, 'integrita');
  assert.deepEqual(reloaded.findings.map(f => f.hidden), [true, false, true]);
  const different = page({ session, pathname: '/another-report.html' });
  assert.equal(different.search.value, '');
  assert.ok(different.findings.every(f => !f.hidden));
});

test('printing reveals filtered warnings and evidence and restores both states', () => {
  const p = page();
  p.filters[1].handlers.click();
  p.details[1].open = true;
  p.window.handlers.beforeprint();
  p.window.handlers.beforeprint();
  assert.deepEqual(p.details.map(x => x.open), [true, true]);
  assert.ok(p.findings.every(x => !x.hidden));
  assert.equal(p.timers.size, 0);
  p.window.handlers.afterprint();
  p.window.handlers.afterprint();
  assert.deepEqual(p.details.map(x => x.open), [false, true]);
  assert.deepEqual(p.findings.map(x => x.hidden), [false, true, true]);
  assert.equal(p.timers.size, 0);
  p.details[1].open = false;
  p.details[1].handlers.toggle();
  assert.equal(p.timers.size, 1);
  assert.equal([...p.timers.values()][0].delay, 3000);
});

test('user pause persists and print cannot override it', () => {
  const session = storage();
  const p = page({ session });
  p.refresh.handlers.click();
  assert.equal(p.refresh.textContent, 'Resume');
  assert.equal(p.liveStatus.textContent, 'Paused');
  assert.equal(p.timers.size, 0);
  p.window.handlers.beforeprint();
  p.window.handlers.afterprint();
  assert.equal(p.timers.size, 0);
  const next = page({ session });
  assert.equal(next.timers.size, 0);
  next.refresh.handlers.click();
  assert.equal(next.timers.size, 1);
  assert.equal(next.refresh.textContent, 'Pause');
  assert.equal(next.liveStatus.textContent, 'Running');
});

test('live refresh waits while a keyboard target or expanded evidence is in use', () => {
  const p = page();
  p.document.activeElement = element({ matches: selector => selector === ':focus-visible' });
  p.document.handlers.focusin();
  assert.equal(p.liveStatus.textContent, 'Reading');
  assert.equal(p.timers.size, 0);

  p.document.activeElement = null;
  p.document.handlers.focusout();
  const deferred = [...p.timers.entries()].find(([, timer]) => timer.delay === 0);
  p.timers.delete(deferred[0]);
  deferred[1].handler();
  assert.equal(p.liveStatus.textContent, 'Running');
  assert.equal(p.timers.size, 1);

  p.details[0].open = true;
  p.details[0].handlers.toggle();
  assert.equal(p.liveStatus.textContent, 'Reading');
  assert.equal(p.timers.size, 0);
  p.details[0].open = false;
  p.details[0].handlers.toggle();
  assert.equal(p.timers.size, 1);
});

test('unexpected stored values fall back to defaults and static reports do not reload', () => {
  const session = storage(), local = storage();
  session.setItem('diskseer-filter:/report.html', 'invalid');
  local.setItem('diskseer-theme', 'invalid');
  const p = page({ session, local, live: false });
  assert.ok(p.findings.every(f => !f.hidden));
  assert.equal(p.root.dataset.theme, 'light');
  p.window.handlers.beforeprint();
  p.window.handlers.afterprint();
  assert.equal(p.timers.size, 0);
});
