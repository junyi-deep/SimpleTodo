import { expect, it } from "vitest";
import type { Task } from "../api/types";
import { localMinute, useTaskTime } from "./taskTime";

const startAt = new Date(2026, 9, 20, 9, 5, 13, 34).getTime();
const plannedEnd = new Date(2026, 9, 20, 23, 59, 59, 999).getTime();
const task = { startAt, plannedEnd, endAt: startAt + 60000 } as Task;

it("编辑已完成任务保留计划截止时间和毫秒精度", () => {
  const editor = useTaskTime(task);
  expect(editor.end.value).toBe(localMinute(plannedEnd));
  expect(editor.span.value).toEqual({
    start: startAt,
    end: plannedEnd,
    followParent: false,
  });
  expect(editor.spanChanged.value).toBe(false);
});

it("未设截止时间的计划不会被完成时间覆盖", () => {
  const editor = useTaskTime({ ...task, plannedEnd: null });
  expect(editor.end.value).toBe("");
  expect(editor.span.value.end).toBeNull();
  expect(editor.spanChanged.value).toBe(false);
});

it("切换为跟随父任务时忽略之前无效的独立日期", () => {
  const editor = useTaskTime(task);
  editor.start.value = "";
  expect(editor.valid.value).toBe(false);
  editor.follow.value = true;
  expect(editor.valid.value).toBe(true);
  expect(editor.span.value).toEqual({
    start: startAt,
    end: plannedEnd,
    followParent: true,
  });
  editor.follow.value = false;
  editor.start.value = localMinute(plannedEnd + 60000);
  expect(editor.valid.value).toBe(false);
});

it("跨窗口合并时以最新计划为基准，保留自己原来的起止时间也会提交", async () => {
  const { ref } = await import("vue");
  const base = ref(task);
  const editor = useTaskTime(base);
  base.value = { ...task, plannedEnd: plannedEnd + 86400000 };
  expect(editor.spanChanged.value).toBe(true);
  editor.end.value = localMinute(base.value.plannedEnd!);
  expect(editor.spanChanged.value).toBe(false);
  expect(editor.span.value.end).toBe(base.value.plannedEnd);
});
