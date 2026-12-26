import { dayString, parseDay, shiftDay } from "../api/types";

export type CaptureInput = { text?: string; sourceUrl?: string };
export type CapturePrefs = {
  date: string | null;
  clock: string;
  tags: string[];
};
export type CapturePreset = {
  offset: number | null;
  clock: string;
  tags: string[];
};
export type CaptureSave = {
  description?: string;
  sourceUrl?: string;
  tags?: string[];
  fireAt?: number;
};
export type Token = {
  kind: "day" | "time" | "tag";
  value: string;
  raw: string;
  start: number;
  key: string;
};
const weekdays = "一二三四五六日";

function readDay(word: string, today: string) {
  if (word === "今天" || word === "今日") return today;
  if (word === "明天" || word === "明日") return shiftDay(today, 1);
  if (word === "后天") return shiftDay(today, 2);
  const weekday = /^(下|本)?周([一二三四五六日天])$/.exec(word);
  if (weekday) {
    let delta =
      weekdays.indexOf(weekday[2].replace("天", "日")) -
      ((parseDay(today).getDay() + 6) % 7);
    if (weekday[1] === "下" || (!weekday[1] && delta < 0)) delta += 7;
    return shiftDay(today, delta);
  }
  if (/^\d{4}[-/]\d{1,2}[-/]\d{1,2}$/.test(word)) {
    const date = word
      .split(/[-/]/)
      .map((s) => s.padStart(2, "0"))
      .join("-");
    if (dayString(parseDay(date)) === date) return date;
  }
}
function readTime(word: string) {
  const match =
    /^(上午|下午|晚上)?(\d{1,2})(?:[：:](\d{2})|点(?:(\d{1,2})分?|(半))?)$/.exec(
      word,
    );
  if (!match) return;
  let h = Number(match[2]);
  const m = Number(match[3] || match[4] || (match[5] ? "30" : "0"));
  if (h > 23 || m > 59 || (match[1] && h > 12)) return;
  if (match[1]) h = (h % 12) + (match[1] === "上午" ? 0 : 12);
  return String(h).padStart(2, "0") + ":" + String(m).padStart(2, "0");
}
// Only complete, standalone tokens count. Fragments in links, IDs, quoted text
// and ambiguous repeated dates stay intact.
export function captureTokens(
  raw: string,
  today: string,
  child = false,
): Token[] {
  const tokens: Token[] = [];
  for (const m of raw.matchAll(/\S+/gu)) {
    const word = m[0];
    const day = !child && readDay(word, today),
      time = !child && readTime(word),
      tag = /^[#＃]([\p{L}\p{N}_-]{1,40})$/u.exec(word)?.[1];
    const value = day || time || tag;
    if (!value) continue;
    const kind = day ? "day" : time ? "time" : "tag";
    tokens.push({
      kind,
      value,
      raw: word,
      start: m.index!,
      key: kind + ":" + value,
    });
  }
  return tokens.filter(
    (t) =>
      t.kind === "tag" ||
      tokens.filter((other) => other.kind === t.kind).length === 1,
  );
}
export function captureTitle(raw: string, tokens: Token[]) {
  if (!tokens.length) return raw.trim();
  let text = raw;
  for (const t of tokens.slice().reverse())
    text = text.slice(0, t.start) + text.slice(t.start + t.raw.length);
  return text.trim().replace(/\s{2,}/g, " ") || raw.trim();
}
export function preset(prefs: CapturePrefs, today: string): CapturePreset {
  const utc = (day: string) => Date.parse(day + "T00:00:00Z");
  return {
    offset:
      prefs.date === null
        ? null
        : Math.round((utc(prefs.date) - utc(today)) / 86400000),
    clock: prefs.date ? prefs.clock : "",
    tags: [...prefs.tags],
  };
}
export function readPreset(data: string, today: string): CapturePrefs {
  const p = JSON.parse(data) as CapturePreset;
  if (
    !p ||
    (p.offset !== null &&
      (!Number.isInteger(p.offset) || Math.abs(p.offset) > 365250)) ||
    !Array.isArray(p.tags) ||
    !p.tags.every((t) => typeof t === "string" && Array.from(t).length <= 40) ||
    (p.clock !== "" && (typeof p.clock !== "string" || !readTime(p.clock)))
  )
    throw Error("预设不可用，请重新保存");
  return {
    date: p.offset === null ? null : shiftDay(today, p.offset),
    clock: p.offset === null ? "" : p.clock,
    tags: p.tags,
  };
}
export function duplicateKey(title: string) {
  return title
    .normalize("NFKC")
    .toLocaleLowerCase()
    .replace(/[\s，。！!、；;,.]+/gu, "");
}
export function selectedTitle(text = "") {
  return Array.from(text.trim().split(/\r?\n/)[0]).slice(0, 160).join("");
}
