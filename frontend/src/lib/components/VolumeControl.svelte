<script lang="ts">
  import Icon from './Icon.svelte';

  let { volume, silent, onToggle, onVolume, onPointerDone } = $props<{
    /** 0 to 1. */
    volume: number;
    silent: boolean;
    onToggle: () => void;
    onVolume: (volume: number) => void;
    /** After a click or drag, to give the focus back. */
    onPointerDone: (event: MouseEvent) => void;
  }>();

  const percent = $derived(silent ? 0 : Math.round(volume * 100));

  function toggle(event: MouseEvent) {
    onToggle();
    onPointerDone(event);
  }
</script>

<div class="video-volume">
  <button class="video-play" type="button" aria-label={silent ? 'Unmute' : 'Mute'} title={silent ? 'Unmute (M)' : 'Mute (M)'} onclick={toggle}>
    <Icon name={silent ? 'volume_off' : 'volume'} size={16} />
  </button>
  <div class="video-volume-popup">
    <div class="video-volume-slider">
      <input type="range" aria-label="Volume" min="0" max="100" step="5" value={percent} oninput={(event) => onVolume(Number(event.currentTarget.value) / 100)} onclick={onPointerDone} />
    </div>
  </div>
</div>
