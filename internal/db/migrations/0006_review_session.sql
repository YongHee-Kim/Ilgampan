-- The agent session that posted a review, so that the verdict can wake exactly
-- that one. Empty if the agent didn't say, and for every other comment.
ALTER TABLE comments ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
