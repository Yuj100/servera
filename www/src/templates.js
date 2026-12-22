// The list of templates. "Run ..." is finished by typing, and the names that answer stand out; Enter
// opens the best of them. The words are weighed as the dashboard weighs them
// (web/src/features/add/find.ts), so both find the same.
(() => {
  const wall = document.querySelector('.all ul'), h1 = document.querySelector('.all h1'), line = document.getElementById('say');
  const input = h1.querySelector('input'), typed = h1.querySelector('.field > span');
  const ask = wall.querySelector('.ask'), items = [...wall.children].filter((li) => li !== ask);
  const RUN = typed.textContent, SAY = line.innerHTML, ASK = ask.textContent, ISSUE = ask.firstChild.href;
  let best = null, found = [];

  // --- finding ----------------------------------------------------------------------------------

  const fold = (s) => s.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '').replaceAll('ı', 'i').replace(/[^\p{L}\p{N}]+/gu, ' ').trim();
  const NOTHING = new Set('a an and app apps alternative any best for free good host hosted i in it like me my of on open or our own run self server software some something source the to tool with'.split(' '));
  const entries = items.map((li) => ({ li, names: li.dataset.names.split('|'), kind: li.dataset.kind, about: li.dataset.about, kin: (li.dataset.kin || '').split(' ') }));
  // Where a word begins in a text; one of two letters only counts whole.
  const at = (text, w) => ` ${text} `.indexOf(w.length > 2 ? ` ${w}` : ` ${w} `);
  // "blogs" finds "blog", "invoice" finds "invoicing".
  const forms = (w) => [w, ...['s', 'e', 'es', 'ing'].filter((end) => w.endsWith(end) && w.length - end.length > 3).map((end) => w.slice(0, -end.length))];
  const weigh = (w, { names, kind, about, kin }) => {
    if (names.includes(w)) return 900;
    if (names.some((n) => n.startsWith(w))) return 800;
    if (names.some((n) => at(n, w) >= 0)) return 700;
    const all = forms(w), said = Math.min(...all.map((f) => at(about, f)).filter((i) => i >= 0));
    if (all.some((f) => at(kind, f) >= 0)) return 600;
    const inside = w.length > 2 && names.some((n) => n.replaceAll(' ', '').includes(w));
    if (said < Infinity) return 500 - Math.min(60, said / 2) + inside * 40;
    return kin.includes(w) ? 420 : inside * 400;
  };
  // The same word but for one wrong, missing, doubled or swapped letter.
  const slip = (a, b) => {
    let i = 0;
    while (i < a.length && a[i] === b[i]) i++;
    const x = a.slice(i), y = b.slice(i);
    return x.slice(1) === y.slice(1) || x === y.slice(1) || x.slice(1) === y || (x[0] === y[1] && x[1] === y[0] && x.slice(2) === y.slice(2));
  };
  const find = (text) => {
    const whole = fold(text), every = whole.split(' ').filter(Boolean), telling = every.filter((w) => !NOTHING.has(w)), words = telling.length ? telling : every;
    let some = entries.map((e) => {
      if (e.names.includes(whole)) return { li: e.li, score: 900 };
      const fits = words.map((w) => weigh(w, e)), missed = fits.filter((f) => !f).length;
      return { li: e.li, missed, score: missed > words.length / 2 ? 0 : fits.reduce((a, b) => a + b, 0) / words.length + e.names.some((n) => n.startsWith(whole)) };
    }).filter((x) => x.score > 0);
    if (some.some((x) => !x.missed)) some = some.filter((x) => !x.missed);
    if (!some.length) some = entries.filter((e) => words.every((w) => w.length > 3 && e.names.some((n) => [-1, 0, 1].some((d) => slip(w, n.slice(0, w.length + d)))))).map(({ li }) => ({ li, score: 1 }));
    return some.sort((a, b) => b.score - a.score).map((x) => x.li);
  };

  // --- the sentence and the wall ----------------------------------------------------------------

  const say = (li) => {
    if (li?.dataset.short) {
      const name = document.createElement('span');
      name.className = 'sr';
      name.textContent = `${li.querySelector('span').textContent}: `;
      line.replaceChildren(name, `${li.dataset.short}.`);
    }
    else if (li || (input.value.trim() && !found.length)) line.textContent = 'Not here yet. An image or a Compose file runs, too.';
    else line.innerHTML = SAY;
  };
  // Letters as large as the window has room for.
  const fit = () => {
    h1.style.fontSize = '';
    const room = h1.clientWidth, needs = h1.scrollWidth;
    if (needs > room) h1.style.fontSize = `${(parseFloat(getComputedStyle(h1).fontSize) * room) / needs}px`;
  };
  // Our own caret stands at the end of the words, the browser's inside them.
  const caret = () => h1.classList.toggle('inside', !!input.value && document.activeElement === input && input.selectionStart < input.value.length);

  const show = () => {
    const text = input.value, seeks = !!fold(text);
    typed.textContent = text || RUN;
    h1.classList.toggle('typed', !!text);
    wall.classList.toggle('seek', seeks);
    found = seeks ? find(text) : [];
    const none = seeks && !found.length;
    if (none) found = [ask];
    items.concat(ask).forEach((li) => li.classList.remove('in', 'best'));
    found.forEach((li, i) => { li.classList.add('in'); li.style.setProperty('--at', i); });
    ask.querySelector('span').textContent = none ? `Ask for ${text.trim()}` : ASK;
    ask.firstChild.href = none ? ISSUE + encodeURIComponent(text.trim()) : ISSUE;
    best = found[0] || null;
    best?.classList.add('best');
    say(best);
    fit();
    caret();
    h1.querySelector('.field').getAnimations({ subtree: true }).forEach((a) => { a.currentTime = 0; });
  };

  // What was typed stands in the address, for a link to it and for the way back.
  let later;
  const keep = () => {
    clearTimeout(later);
    later = setTimeout(() => history.replaceState(history.state, '', input.value.trim() ? `#${encodeURIComponent(input.value.trim().replaceAll(' ', '-'))}` : location.pathname), 300);
  };
  const read = () => {
    let text = location.hash.slice(1);
    try { text = decodeURIComponent(text); } catch { /* as it stands */ }
    input.value = text.replaceAll('-', ' ');
    show();
  };

  input.addEventListener('input', () => { show(); keep(); });
  document.addEventListener('selectionchange', caret);
  input.addEventListener('blur', caret);
  addEventListener('hashchange', read);
  addEventListener('resize', fit);
  wall.addEventListener('pointerover', (e) => { if (e.pointerType === 'mouse') say(e.target.closest('li') || best); });
  wall.addEventListener('pointerleave', () => say(best));
  wall.addEventListener('focusin', (e) => say(e.target.closest('li')));
  wall.addEventListener('focusout', () => say(best));

  // --- the keys ---------------------------------------------------------------------------------

  // The nearest name above, below or beside, as the eye sees them.
  const near = (from, key) => {
    const a = from.getBoundingClientRect(), flat = key === 'ArrowLeft' || key === 'ArrowRight', way = key === 'ArrowRight' || key === 'ArrowDown' ? 1 : -1;
    const shown = [...wall.children].filter((li) => (!wall.classList.contains('seek') || li.classList.contains('in')) && li !== from);
    let to = null, least = Infinity;
    for (const li of shown) {
      const b = li.getBoundingClientRect(), dx = b.left + b.width / 2 - a.left - a.width / 2, dy = b.top - a.top;
      const d = flat ? (dx * way > 0 ? Math.abs(dx) + Math.abs(dy) * 1e3 : Infinity) : dy * way > a.height / 2 ? Math.abs(dy) * 1e3 + Math.abs(dx) : Infinity;
      if (d < least && !(flat && Math.abs(dy) > a.height / 2)) [to, least] = [li, d];
    }
    return to;
  };
  document.addEventListener('keydown', (e) => {
    if (e.metaKey || e.ctrlKey || e.altKey || e.isComposing) return;
    const li = e.target.closest?.('.all li');
    if (e.target === input) {
      if (e.key === 'Enter' && best) best.firstChild.click();
      else if (e.key === 'ArrowDown') (best || items[0]).firstChild.focus();
      else if (e.key === 'Escape' && input.value) { input.value = ''; show(); keep(); } else return;
      e.preventDefault();
    } else if (li && e.key.startsWith('Arrow')) {
      e.preventDefault();
      const to = near(li, e.key);
      if (to) to.firstChild.focus();
      else if (e.key === 'ArrowUp') input.focus();
    } else if (li && e.key === 'Escape') input.focus();
    // Letters typed anywhere belong to the sentence.
    else if (e.key.length === 1 && e.key !== ' ') { if (e.key === '/') e.preventDefault(); input.focus(); }
  });

  // --- coming closer: the name that is chosen becomes the headline of its page ------------------

  const nameOf = (url) => wall.querySelector(`a[href="${new URL(url, location).pathname}"] span`);
  const travel = (url, done) => {
    const el = url && nameOf(url);
    if (!el) return;
    el.style.viewTransitionName = 'name';
    done.finally(() => { el.style.viewTransitionName = ''; });
  };
  addEventListener('pageswap', (e) => { if (e.viewTransition) travel(e.activation?.entry?.url, e.viewTransition.finished); });
  addEventListener('pagereveal', (e) => { if (e.viewTransition) travel(window.navigation?.activation?.from?.url, e.viewTransition.finished); });

  read();
  if (matchMedia('(hover: hover) and (pointer: fine)').matches) input.focus({ preventScroll: true });
})();
