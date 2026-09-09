// A server load cannot see the browser's IANA timezone on the first request;
// the root layout persists it in a `timezone` cookie after hydration and
// invalidates `app:reviewForecast`. Any load that buckets data into calendar
// days reads that cookie through here so its day boundaries agree with the
// forecast's.
export function forecastTimezone(cookieValue: string | undefined): string {
	if (!cookieValue) return 'UTC';
	try {
		new Intl.DateTimeFormat('en', { timeZone: cookieValue });
		return cookieValue;
	} catch {
		return 'UTC';
	}
}
