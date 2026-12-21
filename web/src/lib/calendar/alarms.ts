import { t, tp } from '../i18n/index.svelte';

// Alarms are minutes before the start. An all-day event starts at midnight, so 360 is the evening
// before at 18:00 and -540 the day itself at 9:00.
const DAY = 1440;

export const MAX_ALARMS = 5;
const TIMED = [0, 10, 30, 60, 120, DAY, 7 * DAY];
const ALL_DAY = [-540, 360, 2 * DAY - 540, 7 * DAY - 540];

export const defaultAlarms = (allDay: boolean): number[] => [allDay ? 360 : 60];

/** The usual choices, plus those already set that aren't among them. */
export function alarmChoices(current: number[], allDay: boolean): number[] {
	return [...new Set([...(allDay ? ALL_DAY : TIMED), ...current])].sort((a, b) => a - b);
}

export function alarmLabel(minutes: number, allDay: boolean): string {
	if (allDay) {
		const days = Math.max(0, Math.ceil(minutes / DAY));
		const clock = days * DAY - minutes;
		const time = `${String(Math.floor(clock / 60)).padStart(2, '0')}:${String(clock % 60).padStart(2, '0')}`;
		if (days === 0) return t('alarm.sameDay', { time });
		return tp('alarm.daysBeforeAt', days, { time });
	}
	if (minutes === 0) return t('alarm.atStart');
	if (minutes % (7 * DAY) === 0) return tp('alarm.weeks', minutes / (7 * DAY));
	if (minutes % DAY === 0) return tp('alarm.days', minutes / DAY);
	if (minutes % 60 === 0) return tp('alarm.hours', minutes / 60);
	return tp('alarm.minutes', minutes);
}
