import { openPair, drawPair } from '/demo/pair.min.js';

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

// Derive the cold request plan from this file's index. The live decoder
// may already have some blocks from the last scene, or a full HTTP 200.
const inspector = document.querySelector('.inspector');
const picks = inspector.querySelectorAll('[data-pick]');
const landscapeHeader = 107;
function showRanges(file, name) {
  const blocks = [{ from: 0, to: file.table.from }, ...file.blocks()];
  const required = new Set([blocks[0], file.table]);
  for (let i = file.index(name, 'light')[0]; i >= 0; i = file.frames[i].parent) {
    required.add(file.frames[i].data);
  }
  const runs = [];
  let bytes = 0;
  const bar = inspector.querySelector('.blocks');
  bar.replaceChildren();
  for (const block of blocks) {
    const size = block.to - block.from;
    const segment = document.createElement('i');
    segment.style.flexGrow = size;
    segment.classList.toggle('used', required.has(block));
    bar.append(segment);
    if (!required.has(block)) continue;
    bytes += size;
    const last = runs.at(-1);
    // The header is a separate request. Adjacent data blocks share one.
    if (runs.length > 1 && last.to === block.from) last.to = block.to;
    else runs.push({ from: block.from, to: block.to });
  }
  inspector.querySelector('#needed').textContent = kb(bytes);
  inspector.querySelector('#requests').textContent = runs.map(({from, to}) =>
    'Range: bytes=' + from + '-' + (to - 1)).join('\n');
  for (const button of picks) button.setAttribute('aria-pressed', String(button.dataset.pick === name));
}
for (const button of picks) {
  button.addEventListener('click', () => showScene(button.dataset.pick));
}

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
  const notice = inspector.querySelector('.error');
  notice.hidden = true;
  stage.setAttribute('aria-busy', 'true');
  try {
    landscapes ??= openPair('/home/landscapes.pair', { firstBytes: landscapeHeader });
    const file = await landscapes;
    await Promise.all(['light', 'dark'].map(mode => file.load(name, mode)));
    if (request !== turn) return;
    drawPair(file, demo.querySelector('#day'), name, 'light');
    drawPair(file, demo.querySelector('#night'), name, 'dark');
    showRanges(file, name);
    stage.classList.remove('failed');
    for (const scene of scenes) scene.setAttribute('aria-pressed', String(scene.dataset.scene === name));
    demo.querySelector('#description').textContent = descriptions[name] + ' in daylight and moonlight.';
    slider.disabled = false;
    for (const badge of badges) badge.disabled = false;
  } catch (err) {
    if (request !== turn) return;
    landscapes = null;
    stage.classList.add('failed');
    notice.textContent = 'Unable to load the scene. Try again.';
    notice.hidden = false;
    error.textContent = 'Could not load the scene. Choose a landscape to try again.';
    error.hidden = false;
    console.error(err);
  } finally {
    if (request === turn) stage.removeAttribute('aria-busy');
  }
}
for (const scene of scenes) {
  scene.addEventListener('click', () => showScene(scene.dataset.scene));
}
compare(50);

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
    const file = await loadDialogs();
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

async function loadDialogs() {
  dialogs ??= openPair('/demo/dialogs.pair', { firstBytes: 32768 });
  const file = await dialogs;
  await Promise.all(frames.map((_, i) => file.load(i)));
  return file;
}

async function showColours() {
  const canvas = document.querySelector('#pigment');
  const status = document.querySelector('#profile-status');
  const options = document.querySelectorAll('[data-space]');
  try {
    const file = await openPair('/home/reds.pair');
    await file.load(0);
    const [w, h] = file.size(0);
    canvas.width = w;
    canvas.height = h;
    const ctx = canvas.getContext('2d', { colorSpace: 'display-p3' });
    const wide = ctx.getContextAttributes?.().colorSpace === 'display-p3' && matchMedia('(color-gamut: p3)').matches;
    function render(space) {
      canvas.setAttribute('aria-label', space === 'srgb' ? 'Solid red after conversion to sRGB' :
        space === 'reveal' ? 'PAIR in enhanced contrast' : 'PAIR drawn with two Display P3 reds');
      if (space === 'original') {
        drawPair(file, canvas, 0);
        status.textContent = wide
          ? 'Look for the faint word PAIR. If you see plain red, your screen or browser is not showing Display P3.'
          : 'Your browser does not report a Display P3 screen, so both reds look the same. The file still holds both.';
      } else {
        const reveal = space === 'reveal';
        const pixels = file.rgba(0, 0, reveal ? 'original' : 'srgb');
        // Exaggerate the difference only in the explicitly labelled reveal.
        if (reveal) {
          for (let i = 0; i < pixels.length; i += 4) {
            if (pixels[i] !== 255) pixels.set([255, 242, 205], i);
          }
        }
        ctx.putImageData(new ImageData(pixels, w, h), 0, 0);
        status.textContent = reveal
          ? 'Contrast enhanced. The pale letters mark the second P3 red.'
          : 'Both reds convert to #FF0000 in sRGB. The word disappears.';
      }
      for (const button of options) button.setAttribute('aria-pressed', String(button.dataset.space === space));
    }
    for (const button of options) {
      button.disabled = false;
      button.addEventListener('click', () => render(button.dataset.space));
    }
    // A browser can report P3 and still show sRGB, so start where the word is always visible.
    render('reveal');
  } catch (err) {
    status.textContent = 'The colour sample could not be loaded.';
    console.error(err);
  }
}

function whenNear(element, start) {
  if (!('IntersectionObserver' in window)) return start();
  const observer = new IntersectionObserver(entries => {
    if (entries.some(entry => entry.isIntersecting)) {
      observer.disconnect();
      start();
    }
  }, { rootMargin: '250px' });
  observer.observe(element);
}
// The diagrams are a PAIR file. Wide and narrow screens each fetch only their own layout.
const how = document.querySelector('#how-it-works');
const steps = [...how.querySelectorAll('[data-step]')];
const diagram = document.querySelector('#diagram');
const diagramMode = document.querySelector('#diagram-mode');
const narrow = matchMedia('(max-width: 690px)');
const captions = {
  changed: diagram.getAttribute('aria-label'),
  moved: 'In the longer message, the table moved down 18 pixels, so PAIR copies it. Only the new text is stored. This adds 1.8 KB, for 21.5 KB in total.',
  once: 'A grid of numbered pixels, beside a table that gives each number a light colour and a dark colour. The numbers are the same in both modes. All 12 screenshots take 25.4 KB.',
};
let diagrams, stepRequest = 0, step = 'changed';
async function showStep() {
  const request = ++stepRequest, error = document.querySelector('#diagram-error');
  const light = diagramMode.getAttribute('aria-pressed') === 'true';
  const name = `${step}-${narrow.matches ? 'small' : 'wide'}`;
  for (const button of steps) button.setAttribute('aria-pressed', String(button.dataset.step === step));
  try {
    diagrams ??= openPair('/home/how.pair').catch(err => { diagrams = null; throw err; });
    const file = await diagrams;
    await file.load(name);
    if (request !== stepRequest) return;
    drawPair(file, diagram, name, light ? 'light' : 'dark');
    diagram.setAttribute('aria-label', captions[step]);
    how.classList.toggle('day', light);
    error.hidden = true;
  } catch (err) {
    if (request !== stepRequest) return;
    error.textContent = 'The diagram could not be loaded. Choose a step to try again.';
    error.hidden = false;
    console.error(err);
  }
}
for (const button of steps) button.addEventListener('click', () => { step = button.dataset.step; showStep(); });
diagramMode.addEventListener('click', () => {
  diagramMode.setAttribute('aria-pressed', String(diagramMode.getAttribute('aria-pressed') !== 'true'));
  showStep();
});
narrow.addEventListener('change', () => { if (diagrams) showStep(); });
whenNear(how, () => {
  for (const button of [...steps, diagramMode]) button.disabled = false;
  showStep();
});
whenNear(example, () => {
  for (const button of example.querySelectorAll('button')) button.disabled = false;
  showDialog();
});
whenNear(demo, () => {
  for (const button of scenes) button.disabled = false;
  if (!landscapes) showScene('alpine');
});
whenNear(inspector, () => {
  for (const button of picks) button.disabled = false;
  if (!landscapes) showScene('alpine');
});
whenNear(document.querySelector('.profile'), showColours);

// The large button gives way to the browser's own controls once the video starts.
const video = document.querySelector('.player video');
const watch = document.querySelector('.watch');
watch.hidden = false;
video.controls = false;
watch.addEventListener('click', () => {
  video.play().catch(err => {
    if (err.name !== 'AbortError') video.controls = true;
  });
  video.focus();
});
video.addEventListener('play', () => {
  watch.hidden = true;
  video.controls = true;
});

if (navigator.clipboard?.writeText) {
  let timer;
  for (const copy of document.querySelectorAll('.copy-code')) {
    copy.hidden = false;
    copy.addEventListener('click', async () => {
      const status = document.querySelector('#copied');
      try {
        await navigator.clipboard.writeText(copy.parentElement.querySelector('code').textContent);
        status.textContent = 'Copied';
      } catch {
        status.textContent = 'Select the text above to copy it.';
      }
      clearTimeout(timer);
      timer = setTimeout(() => { status.textContent = ''; }, 3000);
    });
  }
}
