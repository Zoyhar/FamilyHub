// Applies the saved theme and colour before the app starts, so it never flashes the default ones.
// Kept in step with src/lib/appearance.ts, which writes this storage entry.
try {
	var a = JSON.parse(localStorage.getItem('familyhub.appearance') || 'null');
	if (a) {
		var root = document.documentElement;
		if (a.theme && a.theme !== 'system') root.dataset.theme = a.theme;
		if (a.accent) root.dataset.accent = a.accent;
	}
} catch (e) {
	// No storage (private mode): the device's theme and the default colour apply.
}
