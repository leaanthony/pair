// Drives the pictures on the documentation pages. They follow the site's own light/dark
// switch, which is an attribute on <html>.
import './pair.min.js';

const root = document.documentElement;
const system = matchMedia('(prefers-color-scheme: dark)');
// Use the decoder shipped with this repository. A literal pair-image in the
// Markdown would also load the older decoder bundled with the site builder.
const preview = document.querySelector('.pair-demo [data-preview]');
const image = document.createElement('pair-image');
const status = document.querySelector('.pair-demo output');
const tree = document.querySelector('.pair-tree');
const treeImage = document.createElement('pair-image');
const narrow = matchMedia('(max-width: 600px)');
const clip = document.querySelector('.pair-clip');
const clipImage = document.createElement('pair-image');

function follow() {
  const theme = root.getAttribute('data-theme');
  const dark = theme === 'dark' || (theme !== 'light' && system.matches);
  for (const el of [image, treeImage, clipImage]) el.setAttribute('mode', dark ? 'dark' : 'light');
}

new MutationObserver(follow).observe(root, { attributes: true, attributeFilter: ['data-theme'] });
system.addEventListener('change', follow);
follow();

if (preview) {
  image.setAttribute('alt', 'A file export dialog with a list of nine reports');
  image.setAttribute('src', '/demo/dialogs.pair');
  image.setAttribute('name', document.querySelector('.pair-demo input:checked').value);
  for (const input of document.querySelectorAll('.pair-demo input')) {
    input.addEventListener('change', () => image.setAttribute('name', input.value));
  }
  image.addEventListener('load', () => {
    status.textContent = image.dataset.drawn === 'gpu' ? 'Colours applied on your GPU.' : 'Colours applied on your CPU.';
  });
  image.addEventListener('error', () => { status.textContent = 'The demo could not be loaded.'; });
  preview.replaceChildren(image);
}

if (tree) {
  const layout = () => treeImage.setAttribute('name', narrow.matches ? 'tree-small' : 'tree-wide');
  treeImage.setAttribute('alt', 'A tree of screenshots. The original is the root. Four screenshots build on it, and the server error screenshot builds on the finished screenshot. The path from the original to the longer message is highlighted.');
  treeImage.setAttribute('src', '/demo/tree.pair');
  treeImage.addEventListener('error', () => { tree.textContent = 'The diagram could not be loaded.'; });
  layout();
  narrow.addEventListener('change', layout);
  tree.replaceChildren(treeImage);
}

if (clip) {
  clipImage.setAttribute('alt', 'A file export: a report is selected, the export runs, and it finishes.');
  clipImage.setAttribute('autoplay', '');
  clipImage.setAttribute('src', '/demo/export.pair');
  clipImage.setAttribute('name', 'export');
  clipImage.addEventListener('error', () => { clip.textContent = 'The clip could not be loaded.'; });
  clip.replaceChildren(clipImage);
}
