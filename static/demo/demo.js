// Drives the demo on the home page. The picture follows the site's own
// light/dark switch, which is an attribute on <html>.
import './pair.js';

const root = document.documentElement;
const system = matchMedia('(prefers-color-scheme: dark)');
const image = document.querySelector('.pair-demo pair-image');
const status = document.querySelector('.pair-demo output');

function follow() {
  const theme = root.getAttribute('data-theme');
  const dark = theme === 'dark' || (theme !== 'light' && system.matches);
  image.setAttribute('mode', dark ? 'dark' : 'light');
}

if (image) {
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
}
