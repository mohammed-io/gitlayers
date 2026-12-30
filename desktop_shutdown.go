package main

import (
	"encoding/json"
	"slices"
	"sync"
)

// shutdownSteps records what the server is doing while it stops. A watcher
// that arrives late still sees the earlier steps: a signal can start the
// shutdown before the window asks.
type shutdownSteps struct {
	mu      sync.Mutex
	steps   []string
	watcher func([]string)
}

func (s *shutdownSteps) add(step string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.steps = append(s.steps, step)
	if s.watcher != nil {
		s.watcher(slices.Clone(s.steps))
	}
}

func (s *shutdownSteps) watch(watcher func([]string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.watcher = watcher
	watcher(slices.Clone(s.steps))
}

// shutdownScreenScript draws the "shutting down" screen over the current page,
// or redraws its steps. The last step is the one in progress. The page's own
// server is stopping, so nothing here loads anything.
func shutdownScreenScript(steps []string) string {
	if steps == nil {
		steps = []string{}
	}
	list, _ := json.Marshal(steps) // a []string always marshals
	return "(" + shutdownScreenJS + ")(" + string(list) + ");"
}

// Colours are DESIGN.md's background, foreground, secondary and primary.
const shutdownScreenJS = `function (steps) {
  var id = "gitlayers-shutdown";
  var root = document.getElementById(id);
  if (!root) {
    root = document.createElement("div");
    root.id = id;
    root.setAttribute("role", "alertdialog");
    root.setAttribute("aria-modal", "true");
    root.setAttribute("aria-labelledby", id + "-title");
    root.tabIndex = -1;
    root.innerHTML =
      "<style>" +
      "#gitlayers-shutdown{position:fixed;inset:0;z-index:2147483647;display:flex;align-items:center;justify-content:center;padding:24px;background:#0d0d0f;color:#ececee;font:14px/1.5 Inter,-apple-system,BlinkMacSystemFont,sans-serif;outline:none}" +
      "#gitlayers-shutdown section{display:flex;flex-direction:column;gap:24px;width:min(320px,100%)}" +
      "#gitlayers-shutdown h1{margin:0;font-size:20px;font-weight:600}" +
      "#gitlayers-shutdown ul{display:flex;flex-direction:column;gap:12px;margin:0;padding:0;list-style:none;min-height:126px}" +
      "#gitlayers-shutdown li{display:flex;align-items:center;gap:12px;color:#b4b4bc}" +
      "#gitlayers-shutdown li[aria-current]{color:#ececee}" +
      "#gitlayers-shutdown svg{flex:none;width:16px;height:16px;fill:none;stroke:#62dfaa;stroke-width:2;stroke-linecap:round;stroke-linejoin:round}" +
      "#gitlayers-shutdown li[aria-current] svg{animation:gitlayers-spin .9s linear infinite}" +
      "@keyframes gitlayers-spin{to{transform:rotate(360deg)}}" +
      "@media (prefers-reduced-motion:reduce){#gitlayers-shutdown li[aria-current] svg{animation:none}}" +
      "</style><section><h1 id='gitlayers-shutdown-title'>Shutting down gracefully\u2026</h1><ul aria-live='polite'></ul></section>";
    document.body.appendChild(root);
    root.focus();
  }
  var list = root.querySelector("ul");
  list.textContent = "";
  steps.forEach(function (step, i) {
    var active = i === steps.length - 1;
    var item = document.createElement("li");
    if (active) item.setAttribute("aria-current", "step");
    item.innerHTML = active
      ? "<svg viewBox='0 0 16 16' aria-hidden='true'><path d='M8 2a6 6 0 1 1-6 6'/></svg>"
      : "<svg viewBox='0 0 16 16' aria-label='Done'><path d='m3 8.5 3.5 3.5L13 4.5'/></svg>";
    var text = document.createElement("span");
    text.textContent = active ? step + "\u2026" : step;
    item.appendChild(text);
    list.appendChild(item);
  });
}`
