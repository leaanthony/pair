// Drives the demo on the documentation introduction. The picture follows the site's own
// light/dark switch, which is an attribute on <html>.
import './pair.min.js';

const root = document.documentElement;
const system = matchMedia('(prefers-color-scheme: dark)');
// Use the decoder shipped with this repository. A literal pair-image in the
// Markdown would also load the older decoder bundled with the site builder.
const preview = document.querySelector('.pair-demo [data-preview]');
const image = document.createElement('pair-image');
const status = document.querySelector('.pair-demo output');

function follow() {
  const theme = root.getAttribute('data-theme');
  const dark = theme === 'dark' || (theme !== 'light' && system.matches);
  image.setAttribute('mode', dark ? 'dark' : 'light');
}

if (preview) {
  image.setAttribute('alt', 'A file export dialog with a list of nine reports');
  image.setAttribute('src', '/demo/dialogs.pair');
  image.setAttribute('name', document.querySelector('.pair-demo input:checked').value);
  new MutationObserver(follow).observe(root, { attributes: true, attributeFilter: ['data-theme'] });
  system.addEventListener('change', follow);
  for (const input of document.querySelectorAll('.pair-demo input')) {
    input.addEventListener('change', () => image.setAttribute('name', input.value));
  }
  image.addEventListener('load', () => {
    status.textContent = image.dataset.drawn === 'gpu' ? 'Colours applied on your GPU.' : 'Colours applied on your CPU.';
  });
  image.addEventListener('error', () => { status.textContent = 'The demo could not be loaded.'; });
  follow();
  preview.replaceChildren(image);
}
