import { Kbd } from "../ui/kit";
import { IconKeyboard } from "../ui/icons";

export default function KeyboardHint() {
  return (
    <div className="pointer-events-none fixed bottom-3 right-3 z-50 hidden items-center gap-1.5 rounded-lg border border-ink-600 bg-ink-800 px-2 py-1.5 text-txt-mid lg:flex">
      <IconKeyboard size={14} />
      <Kbd>⌘</Kbd>
      <Kbd>K</Kbd>
    </div>
  );
}
