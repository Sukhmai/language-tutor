// Microphone capture for the Shadow takeover. One recorder per ShadowFocus
// instance (created on mount, torn down on close) -- not a singleton like
// selection.svelte.ts.
//
// Capture path: MediaRecorder -> decodeAudioData -> OfflineAudioContext (16 kHz
// mono) -> 16-bit PCM WAV. The AudioWorklet route would avoid the compressed
// intermediate, but needs a separately served worklet module; MediaRecorder +
// decode is the portable choice and the clip is a few seconds either way. The
// scorer requires WAV, so every browser's container (webm/opus, mp4/aac) is
// normalized here rather than server-side (the API image has no ffmpeg).

export type RecorderState = 'idle' | 'recording' | 'encoding';

export type RecordResult =
	| { ok: true; wav: Blob; durationMs: number; peaks: number[] }
	| { ok: false; reason: 'denied' | 'unsupported' | 'empty' | 'error' };

const BAR_COUNT = 40;

// Buckets per second for the finished-recording envelope. Matches the native
// track's waveform_peak_hz so the two waveforms line up bucket-for-bucket.
const PEAK_HZ = 10;

export function createShadowRecorder() {
	let stream: MediaStream | undefined;
	let recorder: MediaRecorder | undefined;
	let chunks: Blob[] = [];
	let audioCtx: AudioContext | undefined;
	let analyser: AnalyserNode | undefined;
	let rafId = 0;
	let startedAt = 0;

	const model = $state({
		state: 'idle' as RecorderState,
		// Trailing window of RMS amplitude (0..1), one entry per animation frame,
		// drives the live "You" bars.
		levels: [] as number[]
	});

	function supported(): boolean {
		return (
			typeof MediaRecorder !== 'undefined' &&
			typeof navigator !== 'undefined' &&
			!!navigator.mediaDevices?.getUserMedia
		);
	}

	async function start(): Promise<{ ok: true } | { ok: false; reason: 'denied' | 'unsupported' }> {
		if (!supported()) return { ok: false, reason: 'unsupported' };
		try {
			stream = await navigator.mediaDevices.getUserMedia({
				audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true }
			});
		} catch {
			return { ok: false, reason: 'denied' };
		}

		chunks = [];
		recorder = new MediaRecorder(stream);
		recorder.ondataavailable = (e) => {
			if (e.data.size > 0) chunks.push(e.data);
		};
		recorder.start();
		startedAt = performance.now();

		audioCtx = new AudioContext();
		analyser = audioCtx.createAnalyser();
		analyser.fftSize = 512;
		audioCtx.createMediaStreamSource(stream).connect(analyser);
		model.levels = [];
		tick();

		model.state = 'recording';
		return { ok: true };
	}

	function tick() {
		if (!analyser) return;
		const buf = new Uint8Array(analyser.fftSize);
		analyser.getByteTimeDomainData(buf);
		let sum = 0;
		for (let i = 0; i < buf.length; i++) {
			const v = (buf[i] - 128) / 128;
			sum += v * v;
		}
		const rms = Math.sqrt(sum / buf.length);
		model.levels = [...model.levels.slice(-(BAR_COUNT - 1)), rms];
		rafId = requestAnimationFrame(tick);
	}

	function stopMeter() {
		if (rafId && typeof cancelAnimationFrame !== 'undefined') cancelAnimationFrame(rafId);
		rafId = 0;
	}

	async function stop(): Promise<RecordResult> {
		if (!recorder || model.state !== 'recording') return { ok: false, reason: 'error' };
		model.state = 'encoding';
		stopMeter();

		const recorded = await new Promise<Blob>((resolve) => {
			recorder!.onstop = () => resolve(new Blob(chunks, { type: chunks[0]?.type ?? 'audio/webm' }));
			recorder!.stop();
		});
		const durationMs = performance.now() - startedAt;
		releaseStream();

		try {
			const { wav, peaks } = await toWav16kMono(recorded);
			model.state = 'idle';
			if (wav.size <= 44) return { ok: false, reason: 'empty' };
			return { ok: true, wav, durationMs, peaks };
		} catch {
			model.state = 'idle';
			return { ok: false, reason: 'error' };
		}
	}

	function cancel() {
		try {
			if (recorder?.state === 'recording') recorder.stop();
		} catch {
			/* already stopped */
		}
		stopMeter();
		releaseStream();
		model.state = 'idle';
		model.levels = [];
	}

	function releaseStream() {
		stream?.getTracks().forEach((t) => t.stop());
		stream = undefined;
		void audioCtx?.close();
		audioCtx = undefined;
		analyser = undefined;
	}

	return {
		get state() {
			return model.state;
		},
		get levels() {
			return model.levels;
		},
		supported,
		start,
		stop,
		cancel
	};
}

async function toWav16kMono(input: Blob): Promise<{ wav: Blob; peaks: number[] }> {
	const decodeCtx = new AudioContext();
	let decoded: AudioBuffer;
	try {
		decoded = await decodeCtx.decodeAudioData(await input.arrayBuffer());
	} finally {
		void decodeCtx.close();
	}

	const targetRate = 16000;
	const frames = Math.max(1, Math.ceil(decoded.duration * targetRate));
	const offline = new OfflineAudioContext(1, frames, targetRate);
	const src = offline.createBufferSource();
	src.buffer = decoded;
	src.connect(offline.destination);
	src.start();
	const rendered = await offline.startRendering();
	const samples = rendered.getChannelData(0);
	return { wav: encodeWav(samples, targetRate), peaks: envelope(samples, targetRate) };
}

// One 0..255 max-abs amplitude value per PEAK_HZ bucket, the same encoding the
// backend precomputes for the native track (GetAudioPlayback.waveformPeaks).
function envelope(samples: Float32Array, sampleRate: number): number[] {
	const bucket = Math.max(1, Math.floor(sampleRate / PEAK_HZ));
	const out: number[] = [];
	for (let i = 0; i < samples.length; i += bucket) {
		let peak = 0;
		const end = Math.min(i + bucket, samples.length);
		for (let j = i; j < end; j++) {
			const v = Math.abs(samples[j]);
			if (v > peak) peak = v;
		}
		out.push(Math.round(Math.min(1, peak) * 255));
	}
	return out;
}

function encodeWav(samples: Float32Array, sampleRate: number): Blob {
	const buffer = new ArrayBuffer(44 + samples.length * 2);
	const view = new DataView(buffer);
	const writeStr = (offset: number, str: string) => {
		for (let i = 0; i < str.length; i++) view.setUint8(offset + i, str.charCodeAt(i));
	};

	writeStr(0, 'RIFF');
	view.setUint32(4, 36 + samples.length * 2, true);
	writeStr(8, 'WAVE');
	writeStr(12, 'fmt ');
	view.setUint32(16, 16, true); // PCM chunk size
	view.setUint16(20, 1, true); // format: PCM
	view.setUint16(22, 1, true); // channels: mono
	view.setUint32(24, sampleRate, true);
	view.setUint32(28, sampleRate * 2, true); // byte rate
	view.setUint16(32, 2, true); // block align
	view.setUint16(34, 16, true); // bits per sample
	writeStr(36, 'data');
	view.setUint32(40, samples.length * 2, true);

	let offset = 44;
	for (let i = 0; i < samples.length; i++, offset += 2) {
		const s = Math.max(-1, Math.min(1, samples[i]));
		view.setInt16(offset, s < 0 ? s * 0x8000 : s * 0x7fff, true);
	}
	return new Blob([buffer], { type: 'audio/wav' });
}
