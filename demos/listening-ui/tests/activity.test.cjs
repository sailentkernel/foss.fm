const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const {join} = require('node:path');
const vm = require('node:vm');

const context = vm.createContext({});
vm.runInContext(readFileSync(join(__dirname, '../activity.js'), 'utf8'), context);
const data = (rows, start, end) => context.activityHistoryData(rows, {start, end});
const plays = (...days) => days.map(day => ({day}));

test('includes both endpoints, excludes outside rows, and sums plays by weekday', () => {
  const result = data(plays('2026-11-01', '2026-11-02', '2026-11-02', '2026-11-03', '2026-11-04'), '2026-11-02', '2026-11-03');
  assert.equal(result.total, 3);
  assert.equal(result.days.length, 2);
  assert.equal(result.days[0].count, 2);
  assert.equal(result.weekday, 0);
  assert.equal(result.share, 67);
  assert.equal(result.offset, 0);
});

test('counts consecutive dates rather than consecutive listens', () => {
  const result = data(plays('2026-11-01', '2026-11-02', '2026-11-02', '2026-11-03', '2026-11-05', '2026-11-06'), '2026-11-01', '2026-11-06');
  assert.equal(result.current, 2);
  assert.equal(result.longest, 3);
  assert.equal(result.days[3].count, 0);
  assert.equal(result.offset, 6);
});

test('allows an unfinished final day but breaks the streak after two empty dates', () => {
  const rows = plays('2026-11-01', '2026-11-02');
  assert.equal(data(rows, '2026-11-01', '2026-11-03').current, 2);
  assert.equal(data(rows, '2026-11-01', '2026-11-04').current, 0);
});

test('empty history has no busiest weekday, percentages, streaks, or filled cells', () => {
  const result = data([], '2026-11-01', '2026-11-16');
  assert.equal(result.total, 0);
  assert.equal(result.weekday, null);
  assert.equal(result.share, 0);
  assert.equal(result.current, 0);
  assert.equal(result.longest, 0);
  assert.ok(result.levels.every(level => level === 0));
});

test('places every date once across leap day, year changes, and DST boundaries', () => {
  for (const [start, end, length] of [
    ['2024-02-28', '2024-03-01', 3],
    ['2025-12-31', '2026-01-01', 2],
    ['2026-03-28', '2026-03-30', 3],
    ['2026-10-24', '2026-10-26', 3],
  ]) {
    const result = data(plays(start, end), start, end);
    assert.equal(result.days.length, length);
    assert.equal(new Set(result.days.map(day => day.day)).size, length);
    assert.equal(result.total, 2);
    assert.equal(result.days.at(-1).day, end);
  }
});

test('rolling calendar ranges clamp month ends and preserve a full leap year', () => {
  assert.equal(context.activityRange('2026-11-16', 12).start, '2025-11-17');
  assert.equal(context.activityRange('2026-05-31', 3).start, '2026-03-01');
  assert.equal(context.activityRange('2024-02-29', 12).start, '2023-03-01');
  const range = context.activityRange('2024-02-29', 12);
  assert.equal(context.activityHistoryData([], range).days.length, 366);
});

test('single-day and tied-weekday histories stay finite and deterministic', () => {
  const single = data(plays('2026-11-16'), '2026-11-16', '2026-11-16');
  assert.equal(single.levels[0], 4);
  assert.equal(single.current, 1);
  assert.equal(single.share, 100);
  assert.equal(data(plays('2026-11-16', '2026-11-17'), '2026-11-16', '2026-11-17').weekday, 0);
});
