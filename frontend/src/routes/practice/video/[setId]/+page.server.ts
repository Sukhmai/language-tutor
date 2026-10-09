import { error, fail } from '@sveltejs/kit';
import { getPracticeClient } from '$lib/server/practiceClient';
import { loadTextContext } from '$lib/server/textProgress';
import { sliceTokens } from '$lib/textContext';
import { parseSaveWordTargets, saveWord, saveWordTargets, unsaveWord, resetWord } from '$lib/server/wordActions';
import { stageCandidates } from '$lib/practice/excerptWords';
import { m } from '$lib/paraglide/messages.js';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({params,locals}) => {
 const client = getPracticeClient(locals.userId);
 let practiceSet;
 try { practiceSet = await client.getSet({setId:params.setId}); }
 catch { error(404,'Practice set not found'); }
 // The set-complete screen shows tier moves and pronunciation from the recap.
 const recap = practiceSet.status === 'completed'
  ? await client.getSetRecap({setId:params.setId}).catch(() => null)
  : null;
 // The set's text, loaded once: every surface (listen-first, cloze and meaning
 // sentences, dictation and shadow lines, the closing passage) selects its
 // token range from this via TargetText instead of fetching its own.
 const textContext = await loadTextContext(locals.userId, practiceSet.textId, textWindow(practiceSet));
 // Only a fresh set opens on listen-first, the one screen that stages the
 // excerpt's new words. An adaptive set is fresh until Begin fixes its roster.
 const fresh = practiceSet.status === 'active' &&
  (practiceSet.adaptive ? !practiceSet.begun : practiceSet.items.every((item) => !item.completed));
 const excerptSlice = fresh && textContext && practiceSet.excerpt
  ? sliceTokens(textContext.content, textContext.tokens, practiceSet.excerpt.tokenStart, practiceSet.excerpt.tokenEnd)
  : null;
 const candidates = excerptSlice ? stageCandidates(excerptSlice.tokens, textContext?.savedSenses ?? {}) : [];
 return { practiceSet, recap, textContext, candidates };
};

// The token window the page works in: the excerpt every item was planned from,
// or the items' own span for a set without one.
function textWindow(set: {excerpt?: {tokenStart: number; tokenEnd: number}; items: {tokenStart: number; tokenEnd: number}[]}) {
 if (set.excerpt) return {tokenStart: set.excerpt.tokenStart, tokenEnd: set.excerpt.tokenEnd};
 return {
  tokenStart: Math.min(...set.items.map((item) => item.tokenStart)),
  tokenEnd: Math.max(...set.items.map((item) => item.tokenEnd))
 };
}

// Token positions posted as a JSON array; anything malformed is dropped.
function parsePositions(value: FormDataEntryValue | null): number[] {
 if (typeof value !== 'string') return [];
 try {
  const parsed: unknown = JSON.parse(value);
  return Array.isArray(parsed) ? parsed.filter((p): p is number => Number.isInteger(p)) : [];
 } catch {
  return [];
 }
}

export const actions: Actions = {
	chooseWord: async ({params,locals,request}) => {
		const form=await request.formData();
		try {return {choice:await getPracticeClient(locals.userId).chooseUseWord({setId:params.setId,itemId:String(form.get('itemId')??''),save:form.get('save')==='true'})};}
		catch {return fail(400,{message:'Could not update this word.'});}
	},
 skip: async ({params,locals,request}) => {
  const form=await request.formData();
  try {await getPracticeClient(locals.userId).skipItem({setId:params.setId,itemId:String(form.get('itemId')??'')});return {skipped:true};}
  catch {return fail(400,{message:'Could not skip this line.'});}
 },
 submit: async ({params,locals,request}) => {
  const form=await request.formData();
  try {return {result:await getPracticeClient(locals.userId).submitAnswer({setId:params.setId,itemId:String(form.get('itemId')??''),submissionId:String(form.get('submissionId')??''),answer:String(form.get('answer')??''),shadowAttemptId:String(form.get('shadowAttemptId')??'')})};}
  catch {return fail(400,{message:'Could not submit this answer.'});}
 },
 // Begin on listen-first: saves the staged words the same way a reader tap
 // does. An adaptive set then fixes its roster from the words that saved and
 // the review words kept; an older set attaches them to its planned items.
 begin: async ({params,locals,request}) => {
  const form = await request.formData();
  const raw = form.get('targets');
  const targets = raw === '[]' ? [] : parseSaveWordTargets(raw);
  if (!targets) return fail(400,{message:m.saveWordErrorGeneric()});
  const saved = targets.length > 0 ? await saveWordTargets(locals.userId, targets) : [];
  if (targets.length > 0 && saved.length === 0) return fail(502,{message:m.saveWordErrorGeneric()});
  const client = getPracticeClient(locals.userId);
  if (form.get('adaptive') === 'true') {
   try {
    await client.beginSet({
     setId: params.setId,
     newPositions: saved.map((target) => target.tokenPosition),
     reviewPositions: parsePositions(form.get('review'))
    });
   } catch {
    return fail(502,{message:m.practiceErrorGeneric()});
   }
  } else {
   // Non-fatal: the words are saved either way, and an unlinked use item
   // still offers its own save prompt.
   await client.linkSavedWords({setId:params.setId}).catch(() => null);
  }
  return {saved, failedCount: targets.length - saved.length};
 },
 abandon: async ({params,locals}) => {await getPracticeClient(locals.userId).abandonSet({setId:params.setId});return {abandoned:true};},
 // HoverToken's shared persistence path posts here on any route that renders it.
 saveWord,
 unsaveWord,
 resetWord
};
