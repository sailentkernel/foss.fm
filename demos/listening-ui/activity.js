/* Calendar days follow the demo's UTC sample dates, as in its listening grid. */
function activityRange(endDay, months) {
  const end = new Date(endDay + 'T00:00:00Z');
  const start = new Date(Date.UTC(end.getUTCFullYear(), end.getUTCMonth() - months, 1));
  const last = new Date(Date.UTC(start.getUTCFullYear(), start.getUTCMonth() + 1, 0)).getUTCDate();
  start.setUTCDate(Math.min(end.getUTCDate(), last) + 1);
  return {start: start.toISOString().slice(0, 10), end: endDay};
}

function activityHistoryData(rows, range) {
  const dayMS = 86400000;
  const start = new Date(range.start + 'T00:00:00Z');
  const end = new Date(range.end + 'T00:00:00Z');
  const counts = new Map();
  for (const row of rows) {
    if (row.day >= range.start && row.day <= range.end) counts.set(row.day, (counts.get(row.day) || 0) + 1);
  }
  const weekdays = Array(7).fill(0);
  const days = [];
  let total = 0, run = 0, longest = 0;
  for (let date = start; date <= end; date = new Date(+date + dayMS)) {
    const day = date.toISOString().slice(0, 10), count = counts.get(day) || 0;
    weekdays[(date.getUTCDay() + 6) % 7] += count;
    total += count;
    run = count ? run + 1 : 0;
    longest = Math.max(longest, run);
    days.push({day, count});
  }
  // An unfinished final day does not break yesterday's streak.
  let index = days.length - 1, current = 0;
  if (days[index]?.count === 0) index--;
  while (index >= 0 && days[index--].count) current++;
  const peak = Math.max(0, ...days.map(day => day.count));
  const best = Math.max(...weekdays);
  return {
    days, total, current, longest,
    weekday: total ? weekdays.indexOf(best) : null,
    share: total ? Math.round(best / total * 100) : 0,
    offset: (start.getUTCDay() + 6) % 7,
    levels: days.map(day => day.count ? Math.min(4, Math.ceil(day.count / peak * 4)) : 0),
  };
}

const activityState = {months: 12};
const activityEndDay = '2026-11-16';
const activityWeekdays = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];
function activityData() {
  return activityHistoryData(listens, activityRange(activityEndDay, activityState.months));
}
function activityDayLabel(day, count) {
  return `${labDayTitle(day)} ${day.slice(0, 4)}: ${fmt(count)} ${count === 1 ? 'play' : 'plays'}`;
}
function activityPreview() {
  const data = activityHistoryData(listens, {start: '2026-09-01', end: activityEndDay});
  return `<div class="activity-preview" aria-hidden="true">${'<i></i>'.repeat(data.offset)}${data.days.map((day, i) => `<i data-level="${data.levels[i]}"></i>`).join('')}</div>`;
}
function activityMarkup() {
  const range = activityRange(activityEndDay, activityState.months), data = activityData();
  const columns = Math.ceil((data.offset + data.days.length) / 7);
  const months = new Map();
  data.days.forEach(({day}, i) => {
    if (i === 0 || day.endsWith('-01')) months.set(Math.floor((data.offset + i) / 7) + 1,
      new Date(day + 'T00:00:00Z').toLocaleDateString('en-GB', {month: 'short', timeZone: 'UTC'}));
  });
  const flame = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M13 3c1 5-4 5-2 10-3-1-4-3-4-5-2 3-4 5-4 8a8 8 0 0 0 16 0c0-5-4-7-6-13Z"/></svg>';
  return `<section class="activity-studio" aria-label="Listening activity history">
    <div class="activity-controls"><label for="activity-range">Show<select id="activity-range">${[12, 6, 3].map(n => `<option value="${n}" ${activityState.months === n ? 'selected' : ''}>Last ${n} months</option>`).join('')}</select></label><span>${labDate(new Date(range.start + 'T00:00:00Z'))} ${range.start.slice(0, 4)} – ${labDate(new Date(range.end + 'T00:00:00Z'))} ${range.end.slice(0, 4)}</span></div>
    <div class="activity-summary">
      <div class="activity-stat"><span class="activity-stat-icon activity-violet">${icon('history')}</span><dl><dt>Tracked plays</dt><dd>${fmt(data.total)}</dd></dl></div>
      <div class="activity-stat"><span class="activity-stat-icon activity-green">${icon('calendar')}</span><dl><dt>Most active day</dt><dd>${data.weekday === null ? 'No plays yet' : activityWeekdays[data.weekday]}<small>${data.share}% of plays</small></dd></dl></div>
      <div class="activity-stat"><span class="activity-stat-icon activity-red">${flame}</span><dl><dt>Current streak</dt><dd>${data.current} ${data.current === 1 ? 'day' : 'days'}<small>Longest: ${data.longest} ${data.longest === 1 ? 'day' : 'days'}</small></dd></dl></div>
    </div>
    <section class="activity-panel" aria-labelledby="activity-chart-title">
      <h2 id="activity-chart-title">Activity history</h2>
      <div class="activity-chart-scroll" tabindex="0" role="group" aria-label="Scrollable listening calendar" aria-describedby="activity-help">
        <div class="activity-calendar" style="--activity-weeks:${columns}">
          <div class="activity-months" aria-hidden="true">${[...months].map(([column, month]) => `<span style="grid-column:${column}">${month}</span>`).join('')}</div>
          <div class="activity-weekdays" aria-hidden="true">${['Mon', '', 'Wed', '', 'Fri', '', 'Sun'].map(day => `<span>${day}</span>`).join('')}</div>
          <div class="activity-days" role="group" aria-label="Daily plays">${'<span class="activity-padding" aria-hidden="true"></span>'.repeat(data.offset)}${data.days.map(({day, count}, i) => `<button type="button" class="activity-day" data-level="${data.levels[i]}" data-calendar-day="${day}" tabindex="${i === data.days.length - 1 ? 0 : -1}" title="${activityDayLabel(day, count)}" aria-label="${activityDayLabel(day, count)}"></button>`).join('')}</div>
        </div>
      </div>
      <div class="activity-legend"><span>Less</span>${[0, 1, 2, 3, 4].map(level => `<i data-level="${level}" aria-hidden="true"></i>`).join('')}<span>More</span></div>
      <p class="activity-inspection" id="activity-day-label" aria-live="polite">${activityDayLabel(activityEndDay, data.days.at(-1).count)}</p>
      <div class="activity-day-picker"><label for="activity-date">Choose a day<input id="activity-date" type="date" min="${range.start}" max="${range.end}" value="${activityEndDay}"></label><button type="button" class="lab-secondary" id="activity-open-day">View day</button></div>
    </section>
    <p class="lab-footnote" id="activity-help">Select a square to open that day. Use arrow keys to move through the calendar, or choose a date below. Sample history ends on 16 November 2026; streaks are measured through that date within the selected range.</p>
  </section>`;
}
function bindActivityEvents() {
  const scroller = $('.activity-chart-scroll');
  scroller.scrollLeft = scroller.scrollWidth;
  $('#activity-range').addEventListener('change', event => {
    activityState.months = Number(event.target.value);
    render();
    $('#activity-range').focus();
    announce(`Showing the last ${activityState.months} months of activity`);
  });
  const buttons = [...document.querySelectorAll('.activity-day')];
  function inspect(button) {
    $('#activity-day-label').textContent = button.getAttribute('aria-label');
    $('#activity-date').value = button.dataset.calendarDay;
  }
  for (const button of buttons) {
    button.addEventListener('pointerenter', () => inspect(button));
    button.addEventListener('focus', () => {
      buttons.forEach(day => day.tabIndex = day === button ? 0 : -1);
      inspect(button);
    });
    button.addEventListener('keydown', event => {
      const steps = {ArrowUp: -1, ArrowDown: 1, ArrowLeft: -7, ArrowRight: 7};
      const index = buttons.indexOf(button);
      let next;
      if (Object.hasOwn(steps, event.key)) next = index + steps[event.key];
      if (event.key === 'Home') next = 0;
      if (event.key === 'End') next = buttons.length - 1;
      if (next === undefined) return;
      event.preventDefault();
      buttons[Math.max(0, Math.min(buttons.length - 1, next))].focus();
    });
  }
  $('#activity-date').addEventListener('change', event => {
    const button = buttons.find(day => day.dataset.calendarDay === event.target.value);
    if (button) inspect(button);
  });
  $('#activity-open-day').addEventListener('click', () => {
    const input = $('#activity-date');
    input.required = true;
    if (input.reportValidity()) showDay(input.value);
  });
}
