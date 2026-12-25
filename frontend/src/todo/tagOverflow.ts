export function fitVisibleTagCount(
  tagWidths: number[],
  containerWidth: number,
  gap = 5,
  overflowWidth = 72,
): number {
  if (containerWidth <= 0 || tagWidths.length === 0) {
    return tagWidths.length;
  }
  const total = tagWidths.reduce(
    (sum, width, index) => sum + width + (index > 0 ? gap : 0),
    0,
  );
  if (total <= containerWidth) {
    return tagWidths.length;
  }
  let used = 0;
  let count = 0;
  for (const width of tagWidths) {
    const next = used + (count > 0 ? gap : 0) + width;
    if (next + gap + overflowWidth > containerWidth) {
      break;
    }
    used = next;
    count += 1;
  }
  return count;
}
