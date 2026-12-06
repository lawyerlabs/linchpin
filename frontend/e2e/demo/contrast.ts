import type { Page } from '@playwright/test';

export async function contrastViolations(page: Page, selector = 'body *') {
  return page.evaluate((selector) => {
    // WCAG 2.x relative-luminance contrast check resolving inherited solid backgrounds.
    const parseColor = (color: string) => {
      const m = color.match(/[\d.]+/g)?.map(Number);
      if (!m || m.length < 3) return null;
      return { r: m[0], g: m[1], b: m[2], a: m.length >= 4 ? m[3] : 1 };
    };
    const luminanceFromRgb = (r: number, g: number, b: number) =>
      [r, g, b]
        .map((v) => {
          const c = v / 255;
          return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
        })
        .reduce((a, v, i) => a + v * [0.2126, 0.7152, 0.0722][i], 0);
    const effectiveBackgroundLuminance = (el: HTMLElement): number | null => {
      let cur: HTMLElement | null = el;
      while (cur) {
        const curStyle = getComputedStyle(cur);
        if (curStyle.backgroundImage !== 'none') return null;
        const parsed = parseColor(curStyle.backgroundColor);
        if (!parsed) return null;
        if (parsed.a === 1) {
          return luminanceFromRgb(parsed.r, parsed.g, parsed.b);
        }
        if (parsed.a > 0) {
          return null;
        }
        cur = cur.parentElement;
      }
      return null;
    };
    const violations: string[] = [];
    for (const el of Array.from(document.querySelectorAll<HTMLElement>(selector))) {
      const hasDirectText = Array.from(el.childNodes).some(
        (node) => node.nodeType === Node.TEXT_NODE && Boolean(node.textContent?.trim()),
      );
      if (!hasDirectText) continue;
      const text = el.innerText?.trim();
      if (!text || el.offsetParent === null) continue;
      const style = getComputedStyle(el);
      if (style.visibility === 'hidden' || style.opacity === '0') continue;
      const parsedFg = parseColor(style.color);
      if (!parsedFg || parsedFg.a < 1) continue;
      const fg = luminanceFromRgb(parsedFg.r, parsedFg.g, parsedFg.b);
      const bg = effectiveBackgroundLuminance(el);
      if (bg === null) continue;
      const ratio = (Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05);
      const fontSize = parseFloat(style.fontSize);
      const large = fontSize >= 24 || (fontSize >= 18.66 && parseInt(style.fontWeight || '400', 10) >= 700);
      const min = large ? 3 : 4.5;
      if (ratio < min) {
        violations.push(
          `${el.tagName.toLowerCase()}'${el.className}' "${text.slice(0, 40)}": ${ratio.toFixed(2)} < ${min}`,
        );
      }
    }
    return violations;
  }, selector);
}
