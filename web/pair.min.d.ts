// Types for pair.min.js. MIT github.com/leaanthony/pair

/** A PAIR file. Get one from openPair() or decodePair(). */
export class PairFile {
  private constructor();
  /** The image names. */
  readonly images: readonly string[];
  /** The mode names, such as 'light' and 'dark'. */
  readonly modes: readonly string[];
  /** The width and height of an image, known without loading it. */
  size(image: string | number): [width: number, height: number];
  /** Fetches whatever an image needs that is not here yet. */
  load(image: string | number, mode?: string | number): Promise<this>;
  /**
   * One image as RGBA bytes, ready for ImageData. The space is 'srgb' unless you
   * give another one. 'original' gives the values stored in the file.
   */
  rgba(image: string | number, mode?: string | number, space?: 'srgb' | 'display-p3' | 'original'): Uint8ClampedArray<ArrayBuffer>;
  /** Frees decoded pixels and shared GPU textures, keeping the compressed data. */
  release(): void;
}

/**
 * Opens a PAIR file by URL, fetching only its header. Call load() before using an image.
 * It asks for the first 4096 bytes. Set firstBytes to Infinity to fetch the whole file.
 */
export function openPair(url: string | URL, options?: { maxPixels?: number; firstBytes?: number }): Promise<PairFile>;

/** Opens a whole PAIR file that is already in memory. load() is not necessary. */
export function decodePair(bytes: Uint8Array, maxPixels?: number): PairFile;

/**
 * Draws an image into a canvas, on the GPU if possible. Returns which was used. If the
 * page shows the canvas at less than half its size, also give the width it has there in
 * screen pixels, so that small text stays readable.
 */
export function drawPair(file: PairFile, canvas: HTMLCanvasElement | OffscreenCanvas, image: string | number, mode?: string | number, shown?: number): 'gpu' | 'cpu';

/** Draws with WebGL2 into a canvas of its own. drawPair() does this for you. */
export class PairRenderer {
  constructor(canvas?: HTMLCanvasElement | OffscreenCanvas);
  readonly canvas: HTMLCanvasElement | OffscreenCanvas;
  draw(file: PairFile, image: string | number, mode?: string | number, space?: 'srgb' | 'display-p3'): void;
  /** Frees the GPU copies of a file's images. Call it before file.release(). */
  release(file: PairFile): void;
}

declare global {
  interface HTMLElementTagNameMap {
    'pair-image': HTMLElement;
  }
}
