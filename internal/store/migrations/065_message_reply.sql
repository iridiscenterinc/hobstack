-- A chat message can reply to an earlier message of the same chat: reply_to is that message (NULL = not a reply),
-- reply_quote a short excerpt of it taken when the reply is saved (shown above the reply and sent to the agent,
-- even when the quoted message is no longer loaded in the chat).
ALTER TABLE messages ADD COLUMN reply_to INTEGER;
ALTER TABLE messages ADD COLUMN reply_quote TEXT NOT NULL DEFAULT '';
