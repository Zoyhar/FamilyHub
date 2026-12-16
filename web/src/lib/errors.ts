import { ApiError, AuthExpiredError, OfflineError } from './api/client';
import { errorMessage, t } from './i18n/index.svelte';

/** User-facing message for a failed API call; empty when the session banner already explains it. */
export function messageFor(error: unknown): string {
	if (error instanceof AuthExpiredError) return '';
	if (error instanceof OfflineError) return t('error.offline');
	if (error instanceof ApiError) return errorMessage(error.code);
	return t('status.error');
}
