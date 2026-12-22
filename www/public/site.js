// servera.build: what every page shares. Each part runs only where the page has it.
const $$ = (s, r = document) => [...r.querySelectorAll(s)];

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
