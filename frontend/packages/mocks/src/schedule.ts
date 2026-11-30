import type { RestaurantDetails } from "@fp/api";

type Schedule = Pick<RestaurantDetails, "workingHours" | "scheduleExceptions">;
const minute = 60_000;
const day = 24 * 60 * minute;

export function restaurantSchedule(timezone: string, now: number): Schedule {
  const future = new Intl.DateTimeFormat("sv-SE", { timeZone: timezone, year: "numeric", month: "2-digit", day: "2-digit" });
  return {
    workingHours: [1, 2, 3, 4, 5, 6, 7].map((dayOfWeek) => ({ dayOfWeek, opensAt: "09:00", closesAt: dayOfWeek >= 5 ? "24:00" : "22:00" })),
    scheduleExceptions: [{ date: future.format(now + 5 * day), closed: true, note: "Санитарный день" }],
  };
}

export function pickupSlotIsOpen(timezone: string, schedule: Schedule, from: number, to: number): boolean {
  const formatter = new Intl.DateTimeFormat("sv-SE", { timeZone: timezone,
    year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
  const intervals = (date: string) => {
    const exceptions = schedule.scheduleExceptions?.filter((e) => e.date === date) ?? [];
    const dayOfWeek = new Date(date).getUTCDay() || 7;
    const windows = exceptions.length ? exceptions.filter((e) => !e.closed) : schedule.workingHours.filter((h) => h.dayOfWeek === dayOfWeek);
    return { exception: exceptions.length > 0, windows };
  };
  for (let at = from; at < to; at = Math.floor(at / minute) * minute + minute) {
    const parts = formatter.formatToParts(at);
    const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((p) => p.type === type)?.value;
    const date = `${part("year")}-${part("month")}-${part("day")}`;
    const time = `${part("hour")}:${part("minute")}`;
    const { exception, windows } = intervals(date);
    if (windows.some(({ opensAt, closesAt }) => opensAt && closesAt && opensAt <= time && (closesAt <= opensAt || time < closesAt))) continue;
    const previous = new Date(Date.parse(date) - day).toISOString().slice(0, 10);
    if (exception || !intervals(previous).windows.some(({ opensAt, closesAt }) => opensAt && closesAt && closesAt <= opensAt && time < closesAt)) return false;
  }
  return true;
}
