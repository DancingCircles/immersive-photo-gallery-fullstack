import assert from 'node:assert/strict';
import test from 'node:test';
import { createCrossOriginImage, createGalleryLoader } from '../../../../features/gallery/scene/cross-origin-image.ts';

void test('gallery image loader enables anonymous CORS before assigning the image URL', () => {
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'Image');
  class FakeImage {
    crossOrigin: string | null = null;
    src = '';
  }
  Object.defineProperty(globalThis, 'Image', {
    configurable: true,
    value: FakeImage,
  });
  try {
    const image = createCrossOriginImage();
    assert.equal(image.crossOrigin, 'anonymous');
  } finally {
    if (previous) Object.defineProperty(globalThis, 'Image', previous);
    else Reflect.deleteProperty(globalThis, 'Image');
  }
});

void test('repeated cards share a load, retry once and can recover after failure', async () => {
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'Image');
  const requests: FakeImage[] = [];
  class FakeImage {
    onerror?: () => void;
    onload?: () => void;
    set src(_value: string) { requests.push(this); }
  }
  Object.defineProperty(globalThis, 'Image', { configurable: true, value: FakeImage });
  try {
    const load = createGalleryLoader();
    const first = load('photo');
    assert.equal(load('photo'), first);
    assert.equal(requests.length, 1);
    requests[0].onerror!();
    assert.equal(requests.length, 2);
    requests[1].onerror!();
    assert.equal(await first, null);
    const recovered = load('photo');
    requests[2].onload!();
    assert.equal(await recovered, requests[2]);
    assert.equal(load('photo'), recovered);
    const preview = load('preview', true);
    requests[3].onerror!();
    assert.equal(await preview, null);
    assert.equal(requests.length, 4);
  } finally {
    if (previous) Object.defineProperty(globalThis, 'Image', previous);
    else Reflect.deleteProperty(globalThis, 'Image');
  }
});
