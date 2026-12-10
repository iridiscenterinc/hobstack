# Tasks from chat questions no longer left hanging (short design)

## Why
Answering a root lead's chat question creates a task for it (team.taskFromQuestion). Two things left that task hanging in
Review, waiting for the user, while the work went on in other tasks (seen 2026-12-10: MobilePushNotifications T-25,
FanCourier Partners T-4, ApiHandling T-44):

1. The task was ByUser, so after the root's run (a root has no report_done) it went to Review for the user's decision,
   although the user had already decided by answering. It is not in Needs you either.
2. In a project without a session per task, the answer note (messages.task_id = the new task) could be taken by a chat
   run started earlier in the same Reconcile (step 0: the root had another decision to make; also "Run now"). That run
   delegated without a parent task, and the task's own run then had nothing to do.

## Decisions
1. taskFromQuestion sets ByUser only when the asker has a lead. A root's question task is its own work: CreatorID nil,
   not ByUser, no stage, so ownRootTask closes it after the root's run ("Accepted automatically (the root lead's own
   task)"; through the reviewer first if the root has one). A worker's question task is unchanged: the user decides.
2. Reconcile's pendingNotes always keeps a note tied to a task the agent still has to work on (Queued / In progress with
   it) for that task's run (chatNotes), with or without a session per task. The run on the task already takes all the
   agent's notes when the setting is off, so nothing is lost.
3. On pause, without a session per task, the answer still wakes the agent at once (tasks do not start on pause), as before.

## Approaches considered
- Show these tasks in Needs you instead of closing them: more clicks for a decision already taken.
- Link the chat run's create_task to the question task as its parent: fixes only the delegation, not the Review wait.

## Not changed
The 3 tasks already waiting stay as they are (the user accepts them). Tasks the root starts from a chat request
(start_task, ByUser) still wait for the user, as designed.
