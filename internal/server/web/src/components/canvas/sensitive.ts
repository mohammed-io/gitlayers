// ---------- review-worthy line classification ----------
//
// Names what a changed line touches, so swipe review can suggest a check. Four
// human-judgment categories from the product brief: secrets/credentials,
// security-sensitive code, data leaving the process (network / messaging),
// and state mutation (SQL DML/DDL, file/process writes, destructive shell).
// It is a deliberately light heuristic: it changes no code styling.
// Every pattern is word-boundary/verb anchored.

export type SensitiveKind = "secret" | "security" | "data" | "mutation";

interface Rule {
  kind: SensitiveKind;
  re: RegExp;
}

const RULES: Rule[] = [
  // secrets / credentials
  {
    kind: "secret",
    re: /\b(?:password|passwd|passphrase|secret|client[_-]?secret|api[_-]?key|access[_-]?key|private[_-]?key|secret[_-]?key|auth[_-]?token|access[_-]?token|refresh[_-]?token|session[_-]?token|token|credentials?|bearer|jwt|oauth|cookie|session[_-]?id|ssh[_-]?key|encryption[_-]?key|signing[_-]?key)\b/i,
  },
  {
    kind: "secret",
    re: /(?:process\.env\.[A-Z0-9_]*(?:KEY|SECRET|TOKEN|PASSWORD|PASS|CREDENTIAL)[A-Z0-9_]*|\.env\b)/,
  },
  // security-sensitive logic / dangerous sinks
  {
    kind: "security",
    re: /\b(?:authenticate|authentication|authorize|authorization|permission|privilege|isAdmin|admin|bypass|chmod|chown|chroot|decrypt|encrypt|certificate|csrf|xss|sqli|injection|sandbox|unsafe)\b/i,
  },
  {
    kind: "security",
    re: /\b(?:eval|exec|execSync|execFile|spawnSync?|system|popen|Function)\s*\(/,
  },
  {
    kind: "security",
    re: /\b(?:dangerouslySetInnerHTML|innerHTML|outerHTML|document\.write|child_process|subprocess|os\.system)\b/,
  },
  // data sending / network egress / messaging
  {
    kind: "data",
    re: /\b(?:fetch|axios|XMLHttpRequest|WebSocket|EventSource|sendBeacon|sendMail|sendEmail|sendMessage|sendRequest|nodemailer|smtp|webhook|upload|publish|telemetry|analytics|curl|wget|grpc)\b/i,
  },
  {
    kind: "data",
    re: /\b(?:http|https|requests|httpx)\.(?:get|post|put|patch|delete|request|stream)\s*\(/i,
  },
  {
    kind: "data",
    re: /\b(?:net\.Dial|http\.Client|http\.NewRequest|urllib\.request)\b/,
  },
  {
    kind: "data",
    re: /\.(?:send|sendMessage|post|put|patch|upload|emit|publish)\s*\(/i,
  },
  // Reassignments, property/index writes and increments. Exclude equality,
  // arrow functions and declarations that only introduce a new binding.
  {
    kind: "mutation",
    re: /^\s*(?:\+\+|--)?[a-zA-Z_$][\w$]*(?:\.[\w$]+|\[[^\]\n]+\])*\s*(?:\+\+|--|(?:[+\-*/%&|^]|\?\?|&&|\|\|)?=(?![=>]))|^\s*(?:\+\+|--)[\w$]+/,
  },
  // mutation: SQL DML/DDL
  {
    kind: "mutation",
    re: /\b(?:INSERT\s+INTO|UPDATE\s+[A-Za-z_][\w."`]*\s+SET|DELETE\s+FROM|DROP\s+(?:TABLE|DATABASE|SCHEMA|INDEX|VIEW)|TRUNCATE(?:\s+TABLE)?|ALTER\s+(?:TABLE|DATABASE|COLUMN)|CREATE\s+(?:TABLE|DATABASE|INDEX|VIEW)|MERGE\s+INTO|GRANT\s+|REVOKE\s+)\b/i,
  },
  // mutation: filesystem / process / database calls
  {
    kind: "mutation",
    re: /\b(?:writeFile(?:Sync)?|appendFile(?:Sync)?|unlink(?:Sync)?|rm(?:Sync)?|rmdir(?:Sync)?|rename(?:Sync)?|copyFile(?:Sync)?|createWriteStream|chmod(?:Sync)?|chown(?:Sync)?|os\.(?:remove|removeall|rename|mkdir|rmdir)|shutil\.(?:rmtree|move|copy)|subprocess\.(?:run|call|Popen))\b/i,
  },
  {
    kind: "mutation",
    re: /\.(?:write|writeFile|writelines|unlink|remove|delete|destroy|drop|truncate|insert|update|upsert|save|commit|push|setItem|removeItem|clear|exec|execute|query|mutate|splice|assign|setHeader|setCookie)\s*\(/i,
  },
  {
    kind: "mutation",
    re: /\b(?:rm\s+-[a-z]*[rf][a-z]*|mkfs|dd\s+if=)\b/i,
  },
];

const cache = new Map<string, SensitiveKind[]>();
const CACHE_LIMIT = 8192;

function classify(text: string): SensitiveKind[] {
  if (!text) return [];
  const hit = cache.get(text);
  if (hit) return hit;
  const kinds: SensitiveKind[] = [];
  for (const rule of RULES) {
    if (rule.re.test(text) && !kinds.includes(rule.kind)) kinds.push(rule.kind);
  }
  if (cache.size >= CACHE_LIMIT) cache.clear();
  cache.set(text, kinds);
  return kinds;
}

/** Categories this line touches (empty when ordinary code). */
export function detectSensitivity(text: string): SensitiveKind[] {
  return classify(text).slice();
}
