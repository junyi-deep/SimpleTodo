import { describe, it, expect } from "vitest";
import {
  calendarDates,
  shiftVisible,
  week,
  overlapLanes,
  overlap,
  eventClock,
  startOf,
  delta,
  shiftClock,
  endOf,
} from "./calendar";
import { intervals, adjustSpan, nudgeDays } from "./gantt";
describe("calendar planning", () => {
  it("changes week origin and skips weekend dates without losing the anchor", () => {
    expect(week("2026-10-23", "sunday")[0]).toBe("2026-10-18");
    expect(
      calendarDates("2026-10", "2026-10-20", "month", "workweek"),
    ).toHaveLength(30);
    expect(shiftVisible("2026-10-23", 1, "workweek")).toBe("2026-10-26");
    expect(shiftVisible("2026-10-26", -1, "workweek")).toBe("2026-10-23");
  });
  it("uses non-overlapping lanes and splits appointments at local midnight", () => {
    const slots = overlapLanes([
      { start: 240, end: 360 },
      { start: 300, end: 370 },
      { start: 360, end: 390 },
      { start: 400, end: 480 },
    ]);
    expect(slots.map((s) => s.lane)).toEqual([0, 1, 0, 0]);
    expect(slots.map((s) => s.group.width)).toEqual([2, 2, 2, 1]);
    expect(overlap(slots[0].slot, slots[2].slot)).toBe(false);
    const ev = {
      id: "f",
      calendarId: "x",
      title: "跨天",
      location: "",
      start: startOf("2026-10-20") - 3600000,
      end: startOf("2026-10-20") + 3600000,
      allDay: false,
    };
    expect(eventClock(ev, "2026-10-19")).toBe("23:00–24:00");
    expect(eventClock(ev, "2026-10-20")).toBe("00:00–01:00");
  });
  it("snaps dates to Monday and draws actual month widths", () => {
    const s = { start: startOf("2026-10-20"), end: endOf("2026-10-23") };
    const next = adjustSpan(s, "move", 5, true, s.start);
    expect(next.start).toBe(startOf("2026-10-26"));
    expect(next.end).toBe(endOf("2026-10-29"));
    const months = intervals("2028-01-31", 33, "month", 3);
    expect(months.map((m) => m.width)).toEqual([3, 87, 9]);
    const monday = startOf("2026-10-19");
    expect(nudgeDays(monday, 1, true, false)).toBe(7);
    expect(nudgeDays(monday, -1, true, false)).toBe(-7);
    expect(nudgeDays(s.start, 1, true, false)).toBe(6);
    expect(nudgeDays(s.start, -1, true, false)).toBe(-1);
    expect(nudgeDays(s.start, 1, false, true)).toBe(7);
  });
});
