<script lang="ts">
  import { continuesPicture, type ImmersiveLook } from '$lib/stores/immersiveView';
  import type { ViewerStageMedia } from '$lib/utils/media';
  import type { ShownPicture } from '$lib/utils/pictureExtension';
  import ViewerBackdrop from './ViewerBackdrop.svelte';
  import ViewerExtension from './ViewerExtension.svelte';

  let { file, source, look, inStage, fullscreen, picture, pictureVersion, extended = $bindable(false) } = $props<{
    file?: ViewerStageMedia;
    /** A small picture of the file for the blurred background. */
    source: string;
    look: ImmersiveLook;
    /** Whether this is behind the file in fullscreen, or behind the whole viewer. */
    inStage: boolean;
    fullscreen: boolean;
    picture: () => ShownPicture | null | undefined;
    /** Changes whenever the picture or its place may have changed. */
    pictureVersion: number;
    /** Whether the background follows the picture right now. */
    extended?: boolean;
  }>();
</script>

<!-- Stays below the extension, for videos and for browsers without WebGL 2. -->
<ViewerBackdrop {file} {source} />
{#if continuesPicture(look) && inStage === fullscreen}
  <ViewerExtension {picture} version={pictureVersion} {look} black={fullscreen} bind:shown={extended} />
{/if}
