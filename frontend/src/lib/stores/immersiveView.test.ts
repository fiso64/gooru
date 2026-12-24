import { get } from 'svelte/store';
import { beforeEach, describe, expect, it } from 'vitest';
import { cycleImmersiveView, immersiveView } from './immersiveView';
import { runtimeConfig } from './runtimeConfig';

function configure(immersiveViewer: boolean, immersiveFullscreen = true, immersiveBackground: 'extend' | 'blur' | 'blur_more' = 'extend') {
  runtimeConfig.set({ ...get(runtimeConfig), immersiveViewer, immersiveFullscreen, immersiveBackground });
}

describe('immersiveView', () => {
  // Another setting than the one a test starts from drops what the test before switched to.
  beforeEach(() => { configure(true, false, 'blur_more'); cycleImmersiveView(false); });

  it('goes through every look and back to the first', () => {
    configure(false);
    expect([1, 2, 3, 4].map(() => cycleImmersiveView(false))).toEqual(['Extend', 'Blur', 'Blur more', 'Off']);
    expect(get(immersiveView)).toEqual({ look: 'off', fullscreen: true });
  });

  it('starts from the configured background', () => {
    configure(true, true, 'blur');
    expect(cycleImmersiveView(false)).toBe('Blur more');
  });

  it('turns the look on in fullscreen that stays black', () => {
    configure(true, false, 'blur');
    expect(cycleImmersiveView(true)).toBe('Extend');
    expect(get(immersiveView)).toEqual({ look: 'extend', fullscreen: true });
  });

  it('leaves black fullscreen alone when switched outside of it', () => {
    configure(true, false);
    cycleImmersiveView(false);
    expect(get(immersiveView)).toEqual({ look: 'blur', fullscreen: false });
  });

  it('follows a setting that is changed afterwards', () => {
    configure(false);
    cycleImmersiveView(false);
    configure(true, true, 'blur_more');
    expect(get(immersiveView).look).toBe('blur_more');
  });
});
