// The 11-character video id from a YouTube watch/short/embed/live or youtu.be
// URL, or null when the URL isn't a recognisable YouTube video.
export function extractVideoId(rawUrl: string): string | null {
	try {
		const url = new URL(rawUrl);
		const host = url.hostname.toLowerCase().replace(/^www\./, '');
		let videoId = '';

		if (host === 'youtu.be') {
			videoId = url.pathname.slice(1).split('/')[0] ?? '';
		} else if (host === 'youtube.com' || host === 'm.youtube.com') {
			videoId = url.searchParams.get('v') ?? '';
			if (!videoId) {
				for (const prefix of ['/shorts/', '/embed/', '/live/']) {
					if (url.pathname.startsWith(prefix)) {
						videoId = url.pathname.slice(prefix.length).split('/')[0] ?? '';
						break;
					}
				}
			}
		}

		return /^[A-Za-z0-9_-]{11}$/.test(videoId) ? videoId : null;
	} catch {
		return null;
	}
}

export function youtubeThumbnail(videoId: string): string {
	return `https://i.ytimg.com/vi/${videoId}/hqdefault.jpg`;
}
