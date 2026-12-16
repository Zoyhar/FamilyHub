import { describe, expect, it } from 'vitest';
import { age, nextBirthday } from './birthdays';

const today = new Date(2026, 11, 16); // 16 December 2026

describe('nextBirthday', () => {
	it('counts days and the age reached', () => {
		expect(nextBirthday('1990-12-20', today)).toMatchObject({ inDays: 4, turns: 36 });
	});

	it('is today on the day itself', () => {
		expect(nextBirthday('2018-12-16', today)).toMatchObject({ inDays: 0, turns: 8 });
	});

	it('rolls over to next year once passed', () => {
		expect(nextBirthday('1950-01-02', today)).toMatchObject({ inDays: 17, turns: 77 });
	});

	it('celebrates 29 February on 28 February in common years', () => {
		const next = nextBirthday('2000-02-29', today);
		expect(next?.date.getMonth()).toBe(1);
		expect(next?.date.getDate()).toBe(28);
	});

	it('rejects malformed dates', () => {
		expect(nextBirthday('20/12/1990', today)).toBeNull();
	});
});

describe('age', () => {
	it('is the completed years', () => {
		expect(age('1990-12-20', today)).toBe(35);
		expect(age('2018-12-16', today)).toBe(8);
		expect(age('2018-12-15', today)).toBe(8);
	});
});
