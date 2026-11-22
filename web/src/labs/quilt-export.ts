function paintText(context: CanvasRenderingContext2D, element: HTMLElement, poster: DOMRect, opacity: number) {
  const node = element.firstChild;
  if (!node?.textContent) return;
  const style = getComputedStyle(element);
  context.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
  if ("letterSpacing" in context) {
    context.letterSpacing = style.letterSpacing === "normal" ? "0px" : style.letterSpacing;
  }
  context.fillStyle = style.color;
  context.globalAlpha = Number(style.opacity) * opacity;
  context.direction = style.direction === "rtl" ? "rtl" : "ltr";
  context.textAlign = "left";

  const range = document.createRange();
  const lines = new Map<number, { start: number; end: number }>();
  let offset = 0;
  // Measure the rendered wrapping so the export follows the preview at any width.
  for (const character of node.textContent) {
    const end = offset + character.length;
    range.setStart(node, offset);
    range.setEnd(node, end);
    const top = range.getBoundingClientRect().top;
    const line = lines.get(top);
    if (line) line.end = end;
    else lines.set(top, { start: offset, end });
    offset = end;
  }
  for (const { start, end } of lines.values()) {
    range.setStart(node, start);
    range.setEnd(node, end);
    const rect = range.getBoundingClientRect();
    const text = node.textContent.slice(start, end).trim().replace(/\s+/g, " ");
    const { fontBoundingBoxAscent, fontBoundingBoxDescent } = context.measureText(text);
    const baseline = rect.top - poster.top + (rect.height + fontBoundingBoxAscent - fontBoundingBoxDescent) / 2;
    context.fillText(text, rect.left - poster.left, baseline);
  }
  context.globalAlpha = 1;
}

export async function exportQuilt(element: HTMLElement) {
  await document.fonts.ready;
  await Promise.all([...element.querySelectorAll("img")].map(image => image.decode()));
  const poster = element.getBoundingClientRect();
  if (!poster.width || !poster.height) throw new Error("The preview is no longer visible.");
  const scale = Math.max(2, 1344 / poster.width);
  const canvas = document.createElement("canvas");
  canvas.width = Math.ceil(poster.width * scale);
  canvas.height = Math.ceil(poster.height * scale);
  const context = canvas.getContext("2d");
  if (!context) throw new Error("Your browser could not create the image.");

  context.scale(scale, scale);
  context.fillStyle = getComputedStyle(element).backgroundColor;
  context.fillRect(0, 0, canvas.width / scale, canvas.height / scale);

  for (const item of element.querySelectorAll<HTMLElement>(".quilt-record, .quilt-poster-footer, .quilt-record img, .quilt-record .sleeve-fallback")) {
    const rect = item.getBoundingClientRect();
    const x = rect.left - poster.left;
    const y = rect.top - poster.top;
    if (item instanceof HTMLImageElement) {
      const size = Math.min(item.naturalWidth, item.naturalHeight);
      context.drawImage(item, (item.naturalWidth - size) / 2, (item.naturalHeight - size) / 2, size, size, x, y, rect.width, rect.height);
      continue;
    }
    const style = getComputedStyle(item);
    if (item.classList.contains("sleeve-fallback")) {
      context.fillStyle = style.backgroundColor;
      context.fillRect(x, y, rect.width, rect.height);
    }
    const border = parseFloat(style.borderTopWidth);
    if (border > 0) {
      context.globalAlpha = Number(style.opacity);
      context.fillStyle = style.borderTopColor;
      context.fillRect(x, y, rect.width, border);
      context.globalAlpha = 1;
    }
  }

  for (const item of element.querySelectorAll<HTMLElement>(".quilt-poster-heading h2, .quilt-poster-heading p, .quilt-record :is(b, strong, small), .quilt-poster-footer span")) {
    const footer = item.closest(".quilt-poster-footer");
    if (item.getClientRects().length) paintText(context, item, poster, footer ? Number(getComputedStyle(footer).opacity) : 1);
  }

  return new Promise<Blob>((resolve, reject) => canvas.toBlob(blob => {
    if (blob) resolve(blob);
    else reject(new Error("The image could not be created."));
  }, "image/png"));
}
