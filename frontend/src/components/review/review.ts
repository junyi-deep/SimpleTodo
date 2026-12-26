import { dayString, parseDay, shiftDay, type Note } from "../../api/types";
export type Range = { from: string; until: string };
export const periods = [
  "本周",
  "上周",
  "本月",
  "近30天",
  "本季度",
  "上季度",
  "本年",
  "去年",
] as const;
export type Period = (typeof periods)[number];
export function preset(period: Period, today: string): Range {
  const date = parseDay(today);
  const week = shiftDay(today, -(date.getDay() + 6) % 7);
  const quarter = Math.floor(date.getMonth() / 3) * 3;
  const start = (month: number) =>
    dayString(new Date(date.getFullYear(), month, 1));
  const toDate = (from: string) => ({ from, until: today });
  switch (period) {
    case "本周":
      return toDate(week);
    case "上周":
      return { from: shiftDay(week, -7), until: shiftDay(week, -1) };
    case "本月":
      return toDate(start(date.getMonth()));
    case "近30天":
      return toDate(shiftDay(today, -29));
    case "本季度":
      return toDate(start(quarter));
    case "上季度":
      return { from: start(quarter - 3), until: shiftDay(start(quarter), -1) };
    case "本年":
      return toDate(start(0));
    case "去年":
      return { from: start(-12), until: shiftDay(start(0), -1) };
  }
}
export interface ReviewQuery extends Range {
  period: string;
  daily: boolean;
  children: boolean;
  status: string;
  basis: string;
  tags: string[];
  search: string;
  drill: string;
  value: string;
  offset: number;
  rows: boolean;
}
export interface ReviewRow {
  id: string;
  rootId: string;
  logicalId: string;
  title: string;
  child: boolean;
  date: string;
  created: string;
  completed: string;
  deadline: string;
  tagIds: string[];
  age: number;
  stale: boolean;
  delayed: boolean;
  late: boolean;
  minutes: number;
  seconds: number;
}
export interface ReviewPeriod extends Range {
  added: number;
  finished: number;
}
export interface ReviewResult {
  current: ReviewPeriod;
  previous: ReviewPeriod;
  total: number;
  done: number;
  days: Record<string, number>;
  tags: Record<string, number>;
  indicators: Record<string, number>;
  minutes: number;
  seconds: number;
  matches: number;
  rows: ReviewRow[];
}
export interface NoteDocument extends Note {
  pinned: boolean;
  archived: boolean;
  tags: string[];
}
export interface NotePage {
  items: NoteDocument[];
  total: number;
}
export interface NoteDraft {
  key: string;
  document: NoteDocument;
  updatedAt: number;
}
export interface NoteTemplate {
  id: string;
  name: string;
  title: string;
  content: string;
}
export interface NoteLink {
  id: string;
  rootId: string;
  logicalId: string;
  title: string;
  date: string;
}
export function emptyDocument(): NoteDocument {
  return {
    id: "",
    title: "",
    content: "",
    createdAt: 0,
    updatedAt: 0,
    version: 0,
    pinned: false,
    archived: false,
    tags: [],
  };
}
export function showTime(ms: number) {
  return new Date(ms).toLocaleString("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}
export function duration(seconds: number) {
  const abs = Math.abs(seconds);
  const sign = seconds < 0 ? "−" : "";
  if (abs > 0 && abs < 60) return sign + abs + "秒";
  const hours = Math.floor(abs / 3600),
    minutes = Math.floor(abs / 60) % 60;
  return (
    sign +
    (hours ? hours + "时" : "") +
    (minutes || !hours ? minutes + "分" : "")
  );
}
export const indicatorNames: Record<string, string> = {
  completed: "已完成",
  pending: "未完成",
  open: "未设截止",
  late: "逾期完成",
  onTime: "准时完成",
  fresh: "不足 7 天",
  week: "7 至 29 天",
  old: "30 天以上",
  stale: "14 天未更新",
  delayed: "自动延期 ≥ 2 次",
};
export const referencePattern = /\[\[任务:([^\]\n]+)\]\]/g;
export function selectedLines(text: string, start: number, end: number) {
  const first = text.slice(0, start).split("\n").length - 1;
  const last =
    first + text.slice(start, end).replace(/\n$/, "").split("\n").length - 1;
  return { first, last };
}
