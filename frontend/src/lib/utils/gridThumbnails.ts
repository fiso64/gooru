// The thumbnails that the grid shows right now. The viewer can draw one of them at once,
// without loading anything.
const thumbnails = new Map<string, HTMLImageElement>();

export function gridThumbnail(fileID: string): HTMLImageElement | undefined {
  const image = thumbnails.get(fileID);
  return image?.complete && image.naturalWidth > 0 ? image : undefined;
}

export function registerGridThumbnail(image: HTMLImageElement, fileID: string) {
  let id = fileID;
  thumbnails.set(id, image);
  const remove = () => { if (thumbnails.get(id) === image) thumbnails.delete(id); };
  return {
    update(next: string) {
      remove();
      id = next;
      thumbnails.set(id, image);
    },
    destroy: remove
  };
}
