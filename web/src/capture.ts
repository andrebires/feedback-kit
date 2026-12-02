/** The largest screenshot, in bytes, as the server allows. */
export const MAX_SHOT = 3 << 20;

/** A screenshot ready to send: the image, its size and a data: URL to preview it (strict CSPs allow no blob: images). */
export interface Shot {
  blob: Blob;
  width: number;
  height: number;
  url: string;
  /** Attached from the device, not captured from the tab. */
  attached: boolean;
}

/** Whether this browser can capture the tab (desktop browsers; phones mostly cannot). */
export const canCapture = () => typeof navigator !== "undefined" && typeof navigator.mediaDevices?.getDisplayMedia === "function";

/** Waits for the next painted frame. */
export const frame = () => new Promise<void>((done) => requestAnimationFrame(() => requestAnimationFrame(() => done())));

/** A data: URL of blob. */
export function dataURL(blob: Blob): Promise<string> {
  return new Promise((done, fail) => {
    const reader = new FileReader();
    reader.onload = () => done(String(reader.result));
    reader.onerror = () => fail(reader.error ?? new Error("read failed"));
    reader.readAsDataURL(blob);
  });
}

/**
 * One frame of the tab, as a JPEG at most 1920 px wide: the browser asks the
 * person to share it first, and the capture stops as soon as the frame is
 * taken. Rejects when they decline.
 */
export async function captureTab(): Promise<Shot> {
  const stream = await navigator.mediaDevices.getDisplayMedia({
    video: { displaySurface: "browser" },
    audio: false,
    preferCurrentTab: true,
    selfBrowserSurface: "include",
  } as DisplayMediaStreamOptions);
  try {
    const video = document.createElement("video");
    video.muted = true;
    video.srcObject = stream;
    await video.play();
    await frame();
    const scale = Math.min(1, 1920 / (video.videoWidth || 1));
    const canvas = document.createElement("canvas");
    canvas.width = Math.round(video.videoWidth * scale);
    canvas.height = Math.round(video.videoHeight * scale);
    const ctx = canvas.getContext("2d");
    if (!ctx) throw new Error("no canvas");
    ctx.drawImage(video, 0, 0, canvas.width, canvas.height);
    const blob = await new Promise<Blob | null>((done) => canvas.toBlob(done, "image/jpeg", 0.85));
    if (!blob) throw new Error("no frame");
    return { blob, width: canvas.width, height: canvas.height, url: await dataURL(blob), attached: false };
  } finally {
    stream.getTracks().forEach((track) => track.stop());
  }
}

/** Reads an image the person attached. Rejects with Error("too_big") above MAX_SHOT, and Error("not_an_image") for anything but PNG or JPEG. */
export async function readImage(file: File): Promise<Shot> {
  if (file.size > MAX_SHOT) throw new Error("too_big");
  if (file.type !== "image/png" && file.type !== "image/jpeg") throw new Error("not_an_image");
  const url = await dataURL(file);
  const size = await new Promise<{ width: number; height: number }>((done, fail) => {
    const img = new Image();
    img.onload = () => done({ width: img.naturalWidth, height: img.naturalHeight });
    img.onerror = () => fail(new Error("not_an_image"));
    img.src = url;
  });
  return { blob: file, ...size, url, attached: true };
}
