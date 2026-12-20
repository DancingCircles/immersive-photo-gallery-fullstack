export function createCrossOriginImage(): HTMLImageElement {
  const image = new Image();
  image.crossOrigin = 'anonymous';
  return image;
}

export function createGalleryLoader() {
  const images = new Map<string, Promise<HTMLImageElement | null>>();
  return (src: string, preview = false) => {
    const cached = images.get(src);
    if (cached) return cached;
    const result = new Promise<HTMLImageElement | null>((resolve) => {
      const image = createCrossOriginImage();
      let retried = false;
      image.onload = () => resolve(image);
      image.onerror = () => {
        if (!preview && !retried) {
          retried = true;
          image.src = src;
          return;
        }
        images.delete(src);
        resolve(null);
      };
      image.src = src;
    });
    if (images.size >= 96) images.delete(images.keys().next().value!);
    images.set(src, result);
    return result;
  };
}
