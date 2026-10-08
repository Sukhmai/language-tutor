<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { captureAnalytics } from '$lib/analytics';
	import { activeCourse } from '$lib/course';
	import { m } from '$lib/paraglide/messages.js';
	import Button from '$lib/ui/Button.svelte';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';
	type Field = { index: number; name: string }; type Template = { ordinal: number; name: string };
	type NoteType = { id: string; name: string; noteCount: number; fields: Field[]; cardTemplates: Template[] };
	type Deck = { id: string; name: string; cardCount: number };
	type Inspection = { packageVersion: string; decks: Deck[]; noteTypes: NoteType[] };
	type Preview = { total: number; createCount: number; mergeCount: number; skipCount: number; scheduleCount: number; samples: Array<{ lemma: string; pos: string; translation: string; action: string; scheduleStatus: string }> };
	let dialog: HTMLDialogElement; let fileInput: HTMLInputElement; let file = $state<File>(); let inspection = $state<Inspection>();
	let selectedTypeId = $state(''); let selectedDecks = $state<string[]>([]); let termField = $state(0); let translationField = $state(1); let posField = $state(-1); let cardOrdinal = $state(0);
	let preview = $state<Preview>(); let status = $state<'idle'|'loading'|'importing'|'done'|'error'>('idle'); let errorText = $state('');
	const noteType = $derived(inspection?.noteTypes.find((n) => n.id === selectedTypeId));
	function open(){if(status==='done'){file=undefined;inspection=undefined;preview=undefined;status='idle';if(fileInput)fileInput.value=''}captureAnalytics('anki transfer opened',{language:activeCourse().language,source:'vocabulary'});dialog.showModal()}
	function namedField(type: NoteType | undefined, names: string[], fallback: number) { return type?.fields.find((field) => names.includes(field.name.trim().toLowerCase()))?.index ?? fallback; }
	function resetMapping(){const type=inspection?.noteTypes.find((n)=>n.id===selectedTypeId);termField=namedField(type,['word','front','term','lemma'],type?.fields[0]?.index??0);translationField=namedField(type,['translation','back','meaning','definition'],type?.fields.find((field)=>field.index!==termField)?.index??termField);posField=namedField(type,['pos','part of speech','part-of-speech'],-1);cardOrdinal=type?.cardTemplates[0]?.ordinal??0;preview=undefined}
	function requestForm(mode:string){if(!file)throw new Error('missing');const form=new FormData();form.set('mode',mode);form.set('file',file);if(mode!=='inspect'){form.set('deckIds',JSON.stringify(selectedDecks));form.set('mappings',JSON.stringify([{noteTypeId:selectedTypeId,termField,translationField,...(posField>=0?{posField}:{}),cardOrdinal}]))}return form}
	async function inspectFile(){file=fileInput.files?.[0];inspection=undefined;preview=undefined;errorText='';if(!file)return;status='loading';try{const response=await fetch('/api/vocab/anki',{method:'POST',body:requestForm('inspect')});if(!response.ok)throw new Error();inspection=await response.json();selectedTypeId=inspection!.noteTypes.find((n)=>n.fields.length>=2&&n.noteCount>0)?.id??'';selectedDecks=inspection!.decks.filter((d)=>d.cardCount>0).map((d)=>d.id);resetMapping();status='idle'}catch{status='error';errorText=m.ankiPackageError()}}
	async function loadPreview(){if(!selectedTypeId||termField===translationField)return;status='loading';try{const response=await fetch('/api/vocab/anki',{method:'POST',body:requestForm('preview')});if(!response.ok)throw new Error();preview=await response.json();status='idle'}catch{status='error';errorText=m.ankiPreviewError()}}
	async function commitImport(){status='importing';try{const response=await fetch('/api/vocab/anki',{method:'POST',body:requestForm('commit')});if(!response.ok)throw new Error();status='done';await invalidateAll()}catch{status='error';errorText=m.ankiImportError()}}
	function toggleDeck(id:string){selectedDecks=selectedDecks.includes(id)?selectedDecks.filter((x)=>x!==id):[...selectedDecks,id];preview=undefined}
</script>

<Button variant="secondary" onclick={open}>{m.ankiTransferButton()}</Button>
<dialog bind:this={dialog}>
	<div class="dialog-head"><span class="dialog-mark" aria-hidden="true">↕</span><div class="dialog-title"><Eyebrow size="md" tone="main">{m.ankiTransferButton()}</Eyebrow><h2>{m.ankiTransferTitle()}</h2><p>{m.ankiTransferDescription()}</p></div><button type="button" class="close" aria-label={m.closeButton()} onclick={() => dialog.close()}>×</button></div>
	<div class="export-line"><div><strong>{m.ankiExportTitle()}</strong><span>{m.ankiExportDescription()}</span></div><Button variant="secondary" href="/api/vocab/anki">{m.ankiExportButton()}</Button></div>
	<div class="rule"><span>{m.ankiImportTitle()}</span></div>
	<label class="file-pick"><span>{file?.name ?? m.ankiChoosePackage()}</span><input bind:this={fileInput} type="file" accept=".apkg,application/apkg" onchange={inspectFile} /></label>
	{#if status==='loading'}<p class="notice" role="status">{m.ankiReadingPackage()}</p>{/if}{#if status==='error'}<p class="error" role="alert">{errorText}</p>{/if}{#if status==='done'}<p class="success" role="status">{m.ankiImportComplete()}</p>{/if}
	{#if inspection && status!=='done'}
		<div class="mapping">
			<label>{m.ankiNoteTypeLabel()}<select bind:value={selectedTypeId} onchange={resetMapping}>{#each inspection.noteTypes as type}<option value={type.id}>{type.name} ({type.noteCount})</option>{/each}</select></label>
			<div class="map-line"><label><span>{m.ankiWordFieldLabel()}</span><select bind:value={termField} onchange={() => preview=undefined}>{#each noteType?.fields??[] as field}<option value={field.index}>{field.name}</option>{/each}</select></label><span class="arrow" aria-hidden="true">→</span><label><span>{m.ankiTranslationFieldLabel()}</span><select bind:value={translationField} onchange={() => preview=undefined}>{#each noteType?.fields??[] as field}<option value={field.index}>{field.name}</option>{/each}</select></label></div>
			<label>{m.ankiPosFieldLabel()}<select bind:value={posField} onchange={() => preview=undefined}><option value={-1}>{m.ankiInferPosOption()}</option>{#each noteType?.fields??[] as field}<option value={field.index}>{field.name}</option>{/each}</select></label>
			<label>{m.ankiScheduleCardLabel()}<select bind:value={cardOrdinal} onchange={() => preview=undefined}>{#each noteType?.cardTemplates??[] as template}<option value={template.ordinal}>{template.name}</option>{/each}</select></label>
			<fieldset><legend>{m.ankiDecksLabel()}</legend>{#each inspection.decks.filter((d)=>d.cardCount>0) as deck}<label class="deck"><input type="checkbox" checked={selectedDecks.includes(deck.id)} onchange={() => toggleDeck(deck.id)} /><span>{deck.name}</span><small>{deck.cardCount}</small></label>{/each}</fieldset>
			{#if !preview}<div class="submit"><Button disabled={status==='loading'||selectedDecks.length===0||termField===translationField} onclick={loadPreview}>{m.ankiPreviewButton()}</Button></div>{/if}
		</div>
	{/if}
	{#if preview && status!=='done'}
		<div class="preview"><div class="counts"><span><strong>{preview.createCount}</strong>{m.ankiNewLabel()}</span><span><strong>{preview.mergeCount}</strong>{m.ankiMatchedLabel()}</span><span><strong>{preview.skipCount}</strong>{m.ankiSkippedLabel()}</span></div><div class="sample-list">{#each preview.samples.slice(0,8) as sample}<div class="sample"><span><strong>{sample.lemma}</strong><small>{sample.pos}</small></span><span>{sample.translation}</span><em>{sample.scheduleStatus}</em></div>{/each}</div><div class="submit"><Button disabled={status==='importing'} onclick={commitImport}>{status==='importing'?m.ankiImportingButton():m.ankiImportButton()}</Button></div></div>
	{/if}
</dialog>

<style>
	dialog {
		width: min(680px, calc(100vw - 2rem));
		max-height: calc(100vh - 2rem);
		padding: 0;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		background: var(--sub-alt-color);
		color: var(--text-color);
		box-shadow: var(--elev-dialog);
		overflow: auto;
	}

	dialog::backdrop {
		background: color-mix(in srgb, var(--bg-color) 78%, transparent);
	}

	.dialog-head {
		display: flex;
		align-items: flex-start;
		gap: 0.75rem;
		padding: 1.25rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
	}

	.dialog-mark {
		display: grid;
		flex: 0 0 1.6rem;
		place-items: center;
		width: 1.6rem;
		height: 1.6rem;
		border: 1px solid var(--sub-color);
		border-radius: 50%;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		font-weight: 600;
	}

	.dialog-title {
		display: flex;
		flex-direction: column;
		gap: 0.3rem;
		min-width: 0;
		flex: 1;
	}

	h2 {
		margin: 0;
		font-family: var(--font-display);
		font-size: var(--text-title-md);
		font-weight: 500;
		line-height: 1.2;
	}

	p {
		margin: 0.35rem 0 0;
		max-width: 58ch;
		color: var(--sub-color);
	}

	.dialog-title p {
		margin: 0;
	}

	.close {
		align-self: start;
		padding: 0.25rem;
		border: 0;
		background: none;
		color: var(--sub-color);
		font-size: 1.4em;
		line-height: 1;
		cursor: pointer;
	}

	.close:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.export-line {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding: 1rem 1.5rem;
	}

	.export-line div {
		display: flex;
		flex-direction: column;
	}

	.export-line span {
		color: var(--sub-color);
		font-size: var(--text-body-sm);
	}

	.rule {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		padding: 0 1.5rem;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.rule:after {
		content: '';
		height: 1px;
		flex: 1;
		background: color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.file-pick {
		display: block;
		margin: 1rem 1.5rem;
		padding: 0.8rem;
		border: 1px dashed var(--sub-color);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		color: var(--text-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-control);
		text-align: center;
		cursor: pointer;
	}

	.file-pick:hover,
	.file-pick:focus-within {
		border-color: var(--main-color);
	}

	.file-pick input {
		position: absolute;
		opacity: 0;
		pointer-events: none;
	}

	.mapping,
	.preview {
		display: grid;
		gap: 0.85rem;
		padding: 0 1.5rem 1.5rem;
	}

	.mapping > label,
	label {
		display: grid;
		gap: 0.3rem;
		font-size: var(--text-body-sm);
		color: var(--sub-color);
	}

	select {
		min-width: 0;
		padding: 0.5rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		border-radius: var(--radius-sm);
		background: var(--sub-alt-color);
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: var(--text-body);
	}

	select:focus {
		outline: none;
		border-color: var(--main-color);
	}

	.map-line {
		display: grid;
		grid-template-columns: 1fr auto 1fr;
		align-items: end;
		gap: 0.7rem;
	}

	.arrow {
		padding-bottom: 0.5rem;
		color: var(--main-color);
	}

	fieldset {
		margin: 0;
		padding: 0.65rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
	}

	legend {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.deck {
		display: flex;
		grid-template-columns: none;
		align-items: center;
		gap: 0.5rem;
		padding: 0.2rem;
	}

	.deck span {
		flex: 1;
		color: var(--text-color);
	}

	.deck small {
		font-family: var(--font-mono);
	}

	.submit {
		justify-self: end;
	}

	.counts {
		display: grid;
		grid-template-columns: repeat(4, 1fr);
		border-block: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.counts span {
		display: flex;
		flex-direction: column;
		padding: 0.65rem;
		text-align: center;
		color: var(--sub-color);
		font-size: var(--text-body-sm);
	}

	.counts strong {
		font-family: var(--font-display);
		font-size: var(--text-title-sm);
		color: var(--text-color);
	}

	.sample-list {
		display: grid;
	}

	.sample {
		display: grid;
		grid-template-columns: 1fr 1.2fr auto;
		gap: 0.7rem;
		padding: 0.45rem 0;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 20%, transparent);
		font-size: var(--text-body-sm);
	}

	.sample > span:first-child {
		display: flex;
		gap: 0.4rem;
	}

	.sample small,
	.sample em {
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		font-style: normal;
	}

	.notice,
	.error,
	.success {
		margin: 0.75rem 1.5rem;
		font-size: var(--text-body-sm);
	}

	.error {
		color: var(--error-color);
	}

	.success {
		color: var(--main-color);
	}

	@media (max-width: 700px) {
		dialog {
			width: calc(100vw - 2rem);
			max-height: calc(100vh - 2rem);
		}

		.map-line {
			grid-template-columns: 1fr;
		}

		.arrow {
			display: none;
		}

		.counts {
			grid-template-columns: repeat(2, 1fr);
		}

		.sample {
			grid-template-columns: 1fr 1fr;
		}

		.sample em {
			display: none;
		}
	}
</style>
