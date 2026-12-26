// Provider marks from @lobehub/icons-static-svg (MIT).
import antigravity from "@lobehub/icons-static-svg/icons/antigravity-color.svg";
import claude from "@lobehub/icons-static-svg/icons/claudecode-color.svg";
import codex from "@lobehub/icons-static-svg/icons/codex-color.svg";
import opencode from "@lobehub/icons-static-svg/icons/opencode.svg";
import type { ProviderID } from "../../lib/model-settings";

const ICONS: Record<ProviderID, string> = { agy: antigravity, opencode, codex, claude };

/** Decorative: the provider's name is always in text or an accessible label. */
export function ProviderIcon({ id, size = 16 }: { id: ProviderID; size?: number }) {
  return (
    <img
      src={ICONS[id]}
      alt=""
      width={size}
      height={size}
      // The OpenCode mark is single-colour black; flip it for the dark theme.
      className={`shrink-0 ${id === "opencode" ? "invert" : ""}`}
    />
  );
}
