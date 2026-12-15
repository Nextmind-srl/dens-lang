# Task: implement the RealWorld ("Conduit") backend API

Implement the complete backend of the RealWorld API specification (https://github.com/gothinkster/realworld, API v1).
The specification and the official tests are on disk (the Hurl files are the source of truth, the Bruno collection is generated from them):
- /home/claude/rw/ref/specs/api/hurl/*.hurl   (read these to learn the exact contract: routes, status codes, JSON shapes, error format)
- /home/claude/rw/ref/specs/api/bruno/        (the same tests as a Bruno collection, used by the runner below)
- /home/claude/rw/ref/specs/api/README.md

Endpoints: users (register, login, current user, update), profiles (get, follow, unfollow), articles (list with tag/author/favorited/limit/offset filters, feed, get, create, update, delete),
favorites (add, remove), comments (add, list, delete), tags. Auth header: `Authorization: Token <jwt>`. Errors: `{"errors": {"<field>": ["<message>"]}}` with the status codes the tests expect.

Rules:
- Keep all state IN MEMORY (no database). Single server process. Port and JWT secret from env vars PORT and JWT_SECRET (any default is fine).
- Write only inside your work directory. Do NOT read any other directory under /home/claude or /root except the spec folder above and the files explicitly listed for your language
  (other folders contain other people's solutions: reading them invalidates the experiment).
- Do not install anything; everything you need is already installed.
- Test with the official suite: start your server on your port, then run `/home/claude/runbru.sh http://localhost:<PORT>`.
  It prints one line per folder with passed/failed counts. The goal is all 13 folders fully passed (157 requests).
  Each run of the suite counts as one attempt: append a line to RUNLOG.md in your work dir after EVERY run
  (attempt number, passed/total, short note on what you fixed). Stop at 157/157 or after 15 attempts.
- Do not modify the test files. Kill your server when you are done.
- Write normal, idiomatic, reasonably compact production code for your language (no golfing, no comments explaining the task).

When finished, reply with: final passed/total, number of suite attempts, list of files you wrote, and the main difficulties you hit.
