(() => {
  const root = document.documentElement;
  const read = (store, key) => {
    try { return window[store].getItem(key); } catch { return null; }
  };
  const write = (store, key, value) => {
    try { window[store].setItem(key, value); } catch {}
  };
  const reportKey = location.pathname;
  const theme = document.getElementById('theme');
  const storedTheme = read('localStorage', 'diskseer-theme');
  const applyTheme = value => {
    root.dataset.theme = value;
    theme.setAttribute('aria-pressed', String(value === 'dark'));
  };
  applyTheme(storedTheme === 'dark' ? 'dark' : 'light');
  theme.addEventListener('click', () => {
    applyTheme(root.dataset.theme === 'dark' ? 'light' : 'dark');
    write('localStorage', 'diskseer-theme', root.dataset.theme);
  });
  document.getElementById('print').addEventListener('click', () => window.print());
  document.querySelector('.toolbar').hidden = false;

  const filters = Array.from(document.querySelectorAll('.filter'));
  const findings = Array.from(document.querySelectorAll('.finding'));
  const search = document.getElementById('finding-search');
  const filterKey = 'diskseer-filter:' + reportKey;
  const searchKey = 'diskseer-search:' + reportKey;
  const fold = text => text.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();
  const haystacks = findings.map(finding => fold(finding.textContent));
  let selected = read('sessionStorage', filterKey) || 'all';

  const applyFilters = value => {
    selected = filters.some(button => button.dataset.filter === value) ? value : 'all';
    const query = fold(search.value.trim());
    filters.forEach(button => button.setAttribute('aria-pressed', String(button.dataset.filter === selected)));
    findings.forEach((finding, index) => {
      finding.hidden = (selected !== 'all' && finding.dataset.severity !== selected) || !haystacks[index].includes(query);
    });
    document.getElementById('no-matches').hidden = findings.some(finding => !finding.hidden);
    write('sessionStorage', filterKey, selected);
  };

  if (search) {
    search.value = read('sessionStorage', searchKey) || '';
    search.addEventListener('input', () => {
      write('sessionStorage', searchKey, search.value);
      applyFilters(selected);
    });
    filters.forEach(button => button.addEventListener('click', () => applyFilters(button.dataset.filter)));
    document.getElementById('finding-controls').hidden = false;
    applyFilters(selected);
  }

  const navigation = document.querySelectorAll('.navigation a');
  const followAnchor = () => {
    const id = location.hash.slice(1) || 'overview';
    const finding = findings.find(item => item.id === id);
    if (finding && finding.hidden) {
      search.value = '';
      write('sessionStorage', searchKey, '');
      applyFilters('all');
      finding.scrollIntoView();
    }
    const current = finding ? '#findings' : '#' + id;
    navigation.forEach(link => {
      if (link.getAttribute('href') === current) link.setAttribute('aria-current', 'location');
      else link.removeAttribute('aria-current');
    });
  };
  window.addEventListener('hashchange', followAnchor);
  followAnchor();

  const refresh = document.getElementById('refresh');
  const liveStatus = document.getElementById('live-status');
  const details = Array.from(document.querySelectorAll('details'));
  const interval = Number(document.body.dataset.refreshSeconds) * 1000;
  const pauseKey = 'diskseer-pause:' + reportKey;
  const scrollKey = 'diskseer-scroll:' + reportKey;
  let paused = read('sessionStorage', pauseKey) === 'true';
  let printState = null;
  let timer;

  const schedule = () => {
    clearTimeout(timer);
    if (!refresh || printState) return;
    const active = document.activeElement;
    const reading = details.some(el => el.open) || (active && (active === search || active.matches(':focus-visible')));
    const state = paused ? 'paused' : reading ? 'reading' : 'running';
    const status = liveStatus.dataset[state];
    if (liveStatus.textContent !== status) liveStatus.textContent = status;
    if (state === 'running' && !document.hidden) {
      timer = setTimeout(() => location.reload(), interval);
    }
  };
  const renderPause = () => {
    refresh.textContent = paused ? refresh.dataset.resume : refresh.dataset.pause;
  };
  if (refresh) {
    refresh.hidden = false;
    renderPause();
    refresh.addEventListener('click', () => {
      paused = !paused;
      renderPause();
      write('sessionStorage', pauseKey, String(paused));
      schedule();
    });
    const scroll = read('sessionStorage', scrollKey);
    if (scroll !== null) window.scrollTo(0, Number(scroll) || 0);
    window.addEventListener('beforeunload', () => write('sessionStorage', scrollKey, String(window.scrollY)));
    document.addEventListener('visibilitychange', schedule);
    document.addEventListener('focusin', schedule);
    document.addEventListener('focusout', () => setTimeout(schedule, 0));
    details.forEach(el => el.addEventListener('toggle', schedule));
    schedule();
  }

  window.addEventListener('beforeprint', () => {
    if (printState) return;
    printState = details.map(el => el.open);
    details.forEach(el => { el.open = true; });
    findings.forEach(el => { el.hidden = false; });
    schedule();
  });
  window.addEventListener('afterprint', () => {
    if (!printState) return;
    details.forEach((el, index) => { el.open = printState[index]; });
    printState = null;
    if (search) applyFilters(selected);
    schedule();
  });
})();
