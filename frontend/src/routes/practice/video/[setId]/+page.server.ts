import { error, fail } from '@sveltejs/kit';
import { getPracticeClient } from '$lib/server/practiceClient';
import { getTextClient } from '$lib/server/textClient';
import { loadSavedLexemes } from '$lib/server/textProgress';
import { parseSaveWordTargets, saveWord, saveWordTargets, unsaveWord } from '$lib/server/wordActions';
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
 // Only a fresh set opens on listen-first, the one screen that needs the
 // excerpt's tokens and the learner's saved words. An adaptive set is fresh
 // until Begin fixes its roster.
 const fresh = practiceSet.status === 'active' &&
  (practiceSet.adaptive ? !practiceSet.begun : practiceSet.items.every((item) => !item.completed));
 const listenFirst = fresh ? await loadListenFirst(locals.userId, practiceSet.textId, practiceSet.excerpt) : null;
 return { practiceSet, recap, listenFirst };
};

// The excerpt as its own passage (offsets rebased onto its text), the saved
// state of its words, and the new words staged for saving on Begin. Null when
// the text can't be loaded: the intro then falls back to the plain excerpt.
async function loadListenFirst(userId: string, textId: string, excerpt?: {tokenStart: number; tokenEnd: number}) {
 if (!excerpt) return null;
 try {
  const {text} = await getTextClient(userId).getText({textId});
  const inRange = (text?.tokens ?? []).filter((t) => t.position >= excerpt.tokenStart && t.position <= excerpt.tokenEnd);
  if (!text || inRange.length === 0) return null;
  const start = inRange[0].start;
  const end = inRange[inRange.length - 1].end;
  const tokens = inRange.map((t) => ({...t, start: t.start - start, end: t.end - start}));
  const savedSenses = await loadSavedLexemes(userId, tokens);
  return {content: text.content.slice(start, end), tokens, savedSenses, candidates: stageCandidates(tokens, savedSenses)};
 } catch {
  return null;
 }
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
 unsaveWord
};
