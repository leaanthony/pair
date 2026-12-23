import { openPair, drawPair } from '/demo/pair.js';

const demo = document.querySelector('#demo');
const stage = demo.querySelector('.stage');
const slider = demo.querySelector('#split');
const badges = demo.querySelectorAll('[data-split]');
const scenes = demo.querySelectorAll('[data-scene]');
const descriptions = {
  alpine: 'A cabin beside an alpine lake',
  coast: 'A lighthouse above a bay with three sailboats',
  desert: 'A winding river between desert mesas'
};

function compare(value) {
  slider.value = value;
  stage.toggleAttribute('data-full', value === 0 || value === 100);
  slider.setAttribute('aria-valuetext', value + '% light, ' + (100 - value) + '% dark');
  stage.style.setProperty('--split', value + '%');
  for (const button of badges) {
    const full = button.dataset.split === String(value);
    button.setAttribute('aria-pressed', String(full));
    button.lastChild.textContent = full ? 'Split' : button.dataset.split === '100' ? 'Light' : 'Dark';
    button.title = full ? 'Return to split view' : 'Show ' + button.textContent.toLowerCase() + ' mode';
  }
}

slider.addEventListener('input', () => compare(slider.valueAsNumber));
slider.addEventListener('dblclick', () => compare(50));
for (const badge of badges) {
  badge.addEventListener('click', () => compare(slider.value === badge.dataset.split ? 50 : Number(badge.dataset.split)));
}

// Share the header, palette and parent frames across scene changes. A slow
// response to an earlier selection must never paint over a newer selection.
let landscapes, turn = 0;
async function showScene(name) {
  const request = ++turn;
  const error = demo.querySelector('.error');
  error.hidden = true;
  stage.setAttribute('aria-busy', 'true');
  try {
    landscapes ??= openPair('/home/landscapes.pair');
    const file = await landscapes;
    await Promise.all(['light', 'dark'].map(mode => file.load(name, mode)));
    if (request !== turn) return;
    drawPair(file, demo.querySelector('#day'), name, 'light');
    drawPair(file, demo.querySelector('#night'), name, 'dark');
    stage.classList.remove('failed');
    for (const scene of scenes) scene.setAttribute('aria-pressed', String(scene.dataset.scene === name));
    demo.querySelector('#description').textContent = descriptions[name] + ' in daylight and moonlight.';
    slider.disabled = false;
    for (const badge of badges) badge.disabled = false;
  } catch (err) {
    if (request !== turn) return;
    landscapes = null;
    stage.classList.add('failed');
    error.textContent = 'Could not load the scene. Choose a landscape to try again.';
    error.hidden = false;
    console.error(err);
  } finally {
    if (request === turn) stage.removeAttribute('aria-busy');
  }
}
for (const scene of scenes) {
  scene.disabled = false;
  scene.addEventListener('click', () => showScene(scene.dataset.scene));
}
compare(50);
showScene('alpine');

const example = document.querySelector('.example');
const theme = example.querySelector('.switch');
const frames = Array.from(example.querySelectorAll('.frames button'));
const states = frames.map(button => button.querySelector('span').textContent);
const kb = bytes => (bytes / 1000).toFixed(1) + ' KB';
let dialogs, previewMode, index = 0, dark = false, change = 0;

// All previews come from dialogs.pair. The labels measure the source PNGs,
// so comparing their sizes doesn't require downloading the original files.
function renderPreviews(file, mode) {
  const scratch = document.createElement('canvas');
  let total = 0;
  frames.forEach((button, i) => {
    drawPair(file, scratch, i, mode);
    const thumb = button.querySelector('canvas');
    const ctx = thumb.getContext('2d');
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(scratch, 0, 0, thumb.width, thumb.height);
    const bytes = Number(button.dataset[mode]);
    total += bytes;
    button.querySelector('small').textContent = kb(bytes);
  });
  example.querySelector('#subtotal').textContent = kb(total);
  previewMode = mode;
}

for (const [i, button] of frames.entries()) {
  button.addEventListener('click', () => {
    index = i;
    showDialog();
  });
}

async function showDialog() {
  const request = ++change;
  const error = example.querySelector('.error');
  const mode = dark ? 'dark' : 'light';
  const image = index;
  error.hidden = true;
  try {
    dialogs ??= openPair('/demo/dialogs.pair', { firstBytes: 32768 });
    const file = await dialogs;
    if (previewMode !== mode) await Promise.all(frames.map((_, i) => file.load(i, mode)));
    if (request !== change) return;
    if (previewMode !== mode) renderPreviews(file, mode);
    frames.forEach((button, i) => button.setAttribute('aria-pressed', String(i === image)));
    const canvas = example.querySelector('#dialog');
    drawPair(file, canvas, image, mode);
    canvas.setAttribute('aria-label', 'Export dialog, ' + states[image] + ', ' + mode + ' mode');
    example.querySelector('#state').textContent = (image + 1) + ' / ' + states.length + ' · ' + states[image];
    theme.setAttribute('aria-pressed', String(dark));
  } catch (err) {
    if (request !== change) return;
    dialogs = previewMode = null;
    error.textContent = 'Preview unavailable. Use the arrows to try another screenshot.';
    error.hidden = false;
    console.error(err);
  }
}
theme.addEventListener('click', () => {
  dark = !dark;
  showDialog();
});
for (const button of example.querySelectorAll('.step')) {
  button.addEventListener('click', () => {
    const step = button.classList.contains('next') ? 1 : -1;
    index = (index + step + states.length) % states.length;
    showDialog();
  });
}

function startDialogs() {
  for (const button of example.querySelectorAll('button')) button.disabled = false;
  showDialog();
}
if ('IntersectionObserver' in window) {
  const observer = new IntersectionObserver(entries => {
    if (entries.some(entry => entry.isIntersecting)) {
      observer.disconnect();
      startDialogs();
    }
  }, { rootMargin: '250px' });
  observer.observe(example);
} else {
  startDialogs();
}

const copy = document.querySelector('.copy-code');
if (navigator.clipboard?.writeText) {
  copy.hidden = false;
  let timer;
  copy.addEventListener('click', async () => {
    const status = document.querySelector('#copied');
    try {
      await navigator.clipboard.writeText(document.querySelector('pre code').textContent);
      status.textContent = 'Commands copied';
    } catch {
      status.textContent = 'Select the commands above to copy them.';
    }
    clearTimeout(timer);
    timer = setTimeout(() => { status.textContent = ''; }, 3000);
  });
}
