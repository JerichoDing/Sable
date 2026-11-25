import type { PromptImage } from "../protocol";

// Match the native composer limits; reject malformed RPC input before starting a turn.
export function validatePromptImages(images: PromptImage[] | undefined): void {
  if (images === undefined) return;
  if (!Array.isArray(images) || images.length > 8) throw new Error("最多添加 8 张图片");
  let total = 0;
  for (const image of images) {
    if (!image || !["image/png", "image/jpeg", "image/gif", "image/webp"].includes(image.mimeType) ||
      typeof image.data !== "string" || image.data.length === 0 || image.data.length > Math.ceil(5 * 1024 * 1024 / 3) * 4 ||
      image.data.length % 4 !== 0 || !/^[A-Za-z0-9+/]+={0,2}$/.test(image.data)) {
      throw new Error("图片格式无效或超过 5 MB");
    }
    const bytes = Buffer.from(image.data, "base64");
    if (bytes.toString("base64") !== image.data || bytes.length > 5 * 1024 * 1024) throw new Error("图片编码无效");
    total += bytes.length;
  }
  if (total > 20 * 1024 * 1024) throw new Error("图片合计不能超过 20 MB");
}
