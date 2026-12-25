import { derived, get, writable } from 'svelte/store';
import { browserPersistenceRegistry, readBrowserSessionPreference, writeBrowserSessionPreference } from '$lib/utils/browserStorage';
import type { ContinuingLook } from '$lib/utils/pictureExtension';
import { runtimeConfig, type RuntimeConfig } from './runtimeConfig';

const looks = ['off', 'extend', 'blur', 'blur_more'] as const;
export type ImmersiveLook = (typeof looks)[number];
export type ImmersiveView = { look: ImmersiveLook; fullscreen: boolean };

/** What the viewer was switched to in this browser session, and the settings it was switched from. */
type Switched = ImmersiveView & { settings: string };

const storageKey = browserPersistenceRegistry.immersiveView.key;
const labels: Record<ImmersiveLook, string> = { off: 'Off', extend: 'Extend', blur: 'Blur', blur_more: 'Blur more' };

function isSwitched(value: unknown): value is Switched | null {
  if (value === null) return true;
  if (typeof value !== 'object') return false;
  const { look, fullscreen, settings } = value as Record<string, unknown>;
  return looks.includes(look as ImmersiveLook) && typeof fullscreen === 'boolean' && typeof settings === 'string';
}

const switched = writable<Switched | null>(readBrowserSessionPreference<Switched | null>(storageKey, null, isSwitched));

function settingsOf(config: RuntimeConfig) {
  return [config.immersiveViewer, config.immersiveFullscreen, config.immersiveBackground].join();
}

/** How the viewer looks now. A setting that is changed later wins over what was switched to before. */
export const immersiveView = derived([runtimeConfig, switched], ([$config, $switched]): ImmersiveView =>
  $switched?.settings === settingsOf($config)
    ? { look: $switched.look, fullscreen: $switched.fullscreen }
    : { look: $config.immersiveViewer ? $config.immersiveBackground : 'off', fullscreen: $config.immersiveFullscreen });

/** Fullscreen can stay black while the viewer is immersive. */
export function lookIn(view: ImmersiveView, fullscreen: boolean): ImmersiveLook {
  return fullscreen && !view.fullscreen ? 'off' : view.look;
}

/** Whether the background is drawn to go on from the picture, instead of being a plain blur. */
export function continuesPicture(look: ImmersiveLook): look is ContinuingLook {
  return look === 'extend' || look === 'blur';
}

/** Switches to the next look for this browser session and returns its name. */
export function cycleImmersiveView(inFullscreen: boolean): string {
  const view = get(immersiveView);
  // Where fullscreen stays black, the first press there turns the immersive look on.
  const look = looks[(looks.indexOf(lookIn(view, inFullscreen)) + 1) % looks.length];
  const next = { look, fullscreen: view.fullscreen || inFullscreen, settings: settingsOf(get(runtimeConfig)) };
  switched.set(next);
  writeBrowserSessionPreference(storageKey, next);
  return labels[look];
}
