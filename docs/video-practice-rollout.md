# Video practice rollout

`00002_post_launch.sql` adds isolated excerpt, item, attempt, and
inspection tables and prevents duplicate active sets for one excerpt. It does
not change or remove old scheduled rows. The new
PracticeService, question worker, and `/practice/video/[setId]` runner must be
deployed before the video page starts using SuggestExcerpts and StartSet.

The current switch stops creating review cards on saves, probes, and Anki
imports. The practice hub directs learners to videos. Existing active card
sets can still finish at `/practice/session`, and their completed recaps remain
readable at `/practice/[sessionId]`. Anki export now writes unscheduled cards;
import retains vocabulary and a prior knowledge estimate without due dates.

After active legacy sessions have drained, remove their write route and API
methods in a separate deployment. The historical scheduling tables must stay
until a later contract migration has replaced all recap dependencies and a
retention decision has been made. Do not drop or rewrite them in this expand
migration.
