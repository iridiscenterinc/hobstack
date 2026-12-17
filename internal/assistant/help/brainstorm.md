# Brainstorm
Ask the team a question: every agent answers, they react to each other, HobStack writes what they agree on, you decide the dispute and the topic ends in a verdict that becomes tasks.

Open it: the project's **Brainstorm** section (`#/p/{project}/brainstorm`). A topic's verdict has its own page
(`#/p/{project}/brainstorm/{topic}/verdict`).

## How it works
- **+ New topic**: Name, Description ("What should the team decide? Goals, limits, what you already tried."),
  Participants, Attach files and **Automatic rounds** (1-5, default 3: the first answers count as one, so 3 = the answers
  and up to 2 rounds of reactions). Create topic: the team answers the description at once.
- Each participant answers with a card: a stance, a title, a summary and fragments. Agents answer one card at a time and
  only when free; their cards go ahead of their queued tasks. **Stop**, **Run now** and **Retry** work on a card.
- When every answer is in, HobStack (not an agent) writes the **Consensus**: a headline and "N common points · N proposed by one · N disputed".
  While it works it says "Reading the answers…"; if it fails, press **Retry**. "Answers changed · Refresh" means an answer
  changed after the consensus was written.
- If something is disputed or only one agent said it, the agents react to each other by themselves (up to the
  Automatic rounds limit, once per topic, after the first question): "Round N: they answer each other". Reactions
  go one agent after another. The pill in the head reads "Round N of M: answers / reactions / verdict".
- **Agree**, **Dispute** and **Ask** on an agent's card put `@<agent> ` (with "I agree: " / "I disagree: ") in the message
  box. **Read all** opens the whole answer: tick the fragments you want ("Tick the parts you need. The rest does not go
  further."), Select all / Deselect all, the arrows move between agents, **Another answer** asks that agent again.
- **Your selection** (once you tick fragments): Clear, **Work only on the selection** (a new round on just those fragments),
  **Make a task from the selection** (opens New task, filled in) and **Save to Memory**.
- Write in "Reply to them, or tag an agent with @" and Send (a new round: all participants, or only the tagged ones,
  then the consensus). The suggested prompts under the consensus fill the box.
- **You decide**: when the consensus has a dispute, pick one option (click again to undo), or **One more round**
  for one more round of reactions beyond the limit.
- **Ask for the verdict** (disabled until the dispute is decided; "Written by <agent>" can be changed): the author writes the
  verdict, then every participant signs it (agrees, or agrees with a reservation and may propose a task).
- The verdict page: Decisions with their sources, "N / M agents sign", **Sign-offs** (a reservation has **Add as a separate task**),
  **Not now** (left out), **Proposed tasks** (untick the ones you do not want). **Accept the verdict and create N tasks** puts
  them in Queued, assigned to their owners, and marks the topic **Decided**: "Verdict accepted. N tasks added to Queued. The topic is marked decided."
  **Undo** deletes them and reopens the topic, but only while none of them has left Queued.
  **Edit the verdict** changes the headline and decision lines (existing sign-offs say "signed before your edit").
  **One more round** and **See the debate** go back to the debate; **Save to Memory** keeps the decision as a memory entry.
- **Save to Files** saves a summary of the topic in the project's Files; **Send to lead** sends it to a lead's chat.
  A decided topic still takes messages and a new verdict.
- **Edit** on a topic has **Archive** / **Unarchive** (the topic moves to the folded "Archived" group under the list).
- **Delete**, next to **Edit** in the topic's header, removes the topic for good after a confirmation: its rounds,
  answers, consensus, verdicts and files. Tasks already created from an accepted verdict stay on the board.
- The topic list shows "1 to decide", "ready for a verdict", "verdict ready" and "decided"; the Brainstorm tab shows how
  many topics wait for you.
- Brainstorm runs read the project only and work even with the team stopped. Topics from the old version keep their ideas,
  shown as answers with no stance.

## Common problems
- A card Failed: Retry on it; if every card fails, check the Claude account (see Troubleshooting).
- "The moderator could not finish.": Retry in the Consensus box; the automatic rounds stop until it works.
- "The verdict could not be written." / "The verdict was stopped.": Retry on the verdict.
- Undo refused: a task of the verdict already left Queued, so the verdict stays accepted.
