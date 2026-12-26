import DOMPurify from "dompurify";
import {
  FORBIDDEN_SVG_TAGS,
  hasExternalUrlRef,
  isSafeSvgHref,
  stripExternalCssRefs,
} from "./svg-policy";

// DOMPurify hooks are global to the default instance. Registered once, at
// module load, so every diagram passes through the same policy.
let hooked = false;

function ensureHooks() {
  if (hooked) return;
  hooked = true;
  DOMPurify.addHook("uponSanitizeElement", (node) => {
    if (node.nodeName.toLowerCase() === "style") {
      node.textContent = stripExternalCssRefs(node.textContent ?? "");
    }
  });
  DOMPurify.addHook("uponSanitizeAttribute", (_node, data) => {
    const name = data.attrName.toLowerCase();
    if (name === "href" || name === "xlink:href") {
      if (!isSafeSvgHref(data.attrValue)) data.keepAttr = false;
      return;
    }
    if (hasExternalUrlRef(data.attrValue)) data.keepAttr = false;
  });
}

/** Returns SVG markup with external references and scripts removed. */
export function sanitizeSvg(svg: string): string {
  ensureHooks();
  return DOMPurify.sanitize(svg, {
    USE_PROFILES: { svg: true, svgFilters: true },
    FORBID_TAGS: FORBIDDEN_SVG_TAGS,
    FORBID_ATTR: ["srcset"],
  });
}
