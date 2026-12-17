export type ShareResult = 'shared' | 'copied' | 'cancelled' | 'failed';

/** True where the system share sheet exists (phones, Safari, Chromium on Windows/ChromeOS). */
export function canShare(): boolean {
	return typeof navigator !== 'undefined' && typeof navigator.share === 'function';
}

/** Opens the system share sheet (WhatsApp, Signal, SMS…), falling back to the clipboard. */
export async function shareOrCopy(text: string, title?: string): Promise<ShareResult> {
	if (canShare()) {
		try {
			await navigator.share({ title, text });
			return 'shared';
		} catch (error) {
			if (error instanceof DOMException && error.name === 'AbortError') return 'cancelled';
		}
	}
	return copy(text);
}

export async function copy(text: string): Promise<ShareResult> {
	try {
		await navigator.clipboard.writeText(text);
		return 'copied';
	} catch {
		return 'failed';
	}
}
