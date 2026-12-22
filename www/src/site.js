// servera.build: what every page shares. Each part runs only where the page has it.
const $$ = (s, r = document) => [...r.querySelectorAll(s)];

addEventListener('scroll', () => document.getElementById('nav')?.classList.toggle('scrolled', scrollY > 8), { passive: true });

// Copy: the word turns for a moment. Where the browser does not allow it the text is selected
// instead, ready for the reader's own keys.
$$('[data-copy]').forEach((b) => b.addEventListener('click', async () => {
  try {
    await navigator.clipboard.writeText(b.dataset.copy);
  } catch {
    const text = b.parentElement.querySelector('code');
    if (text) getSelection().selectAllChildren(text);
    return;
  }
  b.classList.add('done');
  setTimeout(() => b.classList.remove('done'), 1600);
}));

// The gallery's search: a category with nothing left goes too.
document.getElementById('q')?.addEventListener('input', (e) => {
  const q = e.target.value.trim().toLowerCase();
  $$('.tpl').forEach((t) => t.classList.toggle('out', !!q && !t.dataset.name.includes(q)));
  $$('.tg-cat').forEach((c) => { c.hidden = !!q && !c.querySelector('.tpl:not(.out)'); });
  const none = document.querySelector('.tg-empty');
  if (none) none.hidden = !$$('.tpl').every((t) => t.classList.contains('out'));
});
