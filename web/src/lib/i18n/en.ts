export const en = {
	'app.name': 'FamilyHub',
	'app.tagline': 'Calendar, lists and family in one place',

	'greeting.morning': 'Good morning, {name}',
	'greeting.afternoon': 'Good afternoon, {name}',
	'greeting.evening': 'Good evening, {name}',
	'greeting.anonymous': 'Welcome',

	'nav.home': 'Home',
	'nav.calendar': 'Calendar',
	'nav.lists': 'Lists',
	'nav.members': 'Members',
	'nav.settings': 'Settings',

	'module.calendar.description': 'Shared and personal events, reminders, places',
	'module.lists.description': 'Groceries, to-dos and gift lists',
	'module.members.description': 'Households, groups and birthdays',
	'module.comingSoon': 'Coming soon',

	'status.offline': 'You are offline. Showing the last known data.',
	'status.loading': 'Loading…',
	'status.error': 'Something went wrong. Please try again.',
	'status.retry': 'Retry',
	'session.expired': 'Your session has expired.',
	'session.signIn': 'Sign in again',
	'update.available': 'A new version is available.',
	'update.reload': 'Reload',

	'install.title': 'Install FamilyHub',
	'install.ios': 'Tap the Share button, then "Add to Home Screen" to get notifications and offline access.',
	'install.dismiss': 'Not now',

	'settings.title': 'Settings',
	'settings.language': 'Language',
	'settings.language.device': 'Same as device',
	'settings.account': 'Account',
	'settings.signedInAs': 'Signed in as {email}',
	'settings.version': 'Version {version}',
	'settings.saved': 'Saved',

	'locale.fr': 'Français',
	'locale.en': 'English'
} as const satisfies Record<string, string>;
