import { json } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { loadStudyLanguage } from '$lib/server/studyLanguage';
import type { RequestHandler } from './$types';

const MAX_PACKAGE_BYTES = 25 * 1024 * 1024;

function packageBytes(file: FormDataEntryValue | null): Promise<Uint8Array> {
	if (!(file instanceof File)) throw new Error('missing_file');
	if (file.size === 0 || file.size > MAX_PACKAGE_BYTES) throw new Error('invalid_size');
	if (!file.name.toLowerCase().endsWith('.apkg')) throw new Error('invalid_type');
	return file.arrayBuffer().then((value) => new Uint8Array(value));
}

export const POST: RequestHandler = async ({ request, locals, url }) => {
	try {
		const form = await request.formData();
		const mode = String(form.get('mode') ?? 'inspect');
		const bytes = await packageBytes(form.get('file'));
		const language = await loadStudyLanguage(locals.userId, url);
		const client = getVocabClient(locals.userId);
		if (mode === 'inspect') {
			const result = await client.inspectAnkiImport({ package: bytes, language });
			return json({
				packageVersion: result.packageVersion,
				decks: result.decks.map((d) => ({ id: d.id, name: d.name, cardCount: d.cardCount })),
				noteTypes: result.noteTypes.map((n) => ({
					id: n.id, name: n.name, noteCount: n.noteCount,
					fields: n.fields.map((f) => ({ index: f.index, name: f.name })),
					cardTemplates: n.cardTemplates.map((t) => ({ ordinal: t.ordinal, name: t.name }))
				}))
			});
		}
		const deckIds = JSON.parse(String(form.get('deckIds') ?? '[]')) as string[];
		const mappings = JSON.parse(String(form.get('mappings') ?? '[]')) as Array<{
			noteTypeId: string; termField: number; translationField: number; posField?: number; cardOrdinal: number;
		}>;
		if (mode === 'preview') {
			const result = await client.previewAnkiImport({ package: bytes, language, deckIds, mappings });
			return json(result);
		}
		if (mode === 'commit') {
			const result = await client.commitAnkiImport({ package: bytes, language, deckIds, mappings });
			return json(result);
		}
		return json({ error: 'invalid_mode' }, { status: 400 });
	} catch (error) {
		const reason = error instanceof Error && ['missing_file', 'invalid_size', 'invalid_type'].includes(error.message)
			? error.message : 'package_failed';
		return json({ error: reason }, { status: 400 });
	}
};

export const GET: RequestHandler = async ({ locals, url }) => {
	try {
		const language = await loadStudyLanguage(locals.userId, url);
		const result = await getVocabClient(locals.userId).exportAnkiPackage({ language });
		return new Response(new Blob([result.package as Uint8Array<ArrayBuffer>]), {
			headers: {
				'Content-Type': 'application/apkg',
				'Content-Disposition': `attachment; filename="${result.filename}"`,
				'Cache-Control': 'private, no-store'
			}
		});
	} catch {
		return json({ error: 'export_failed' }, { status: 502 });
	}
};
