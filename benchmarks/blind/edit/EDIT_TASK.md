# Task: three small changes to an existing RealWorld ("Conduit") backend

You are maintaining a backend that somebody else wrote. It already implements the RealWorld API and passes the
official RealWorld test suite (157/157). Your job is to apply the three change requests below **with the smallest,
cleanest edit you can**, without breaking anything.

## Rules
- Work only inside your work dir (given in your language file). Do not read any other directory under /home/claude,
  except the files your language file explicitly allows.
- Do not rewrite the program: change only what the requests need. Keep the existing style of the code.
- After your changes the official suite must still pass 157/157:
  `/home/claude/runbru.sh http://localhost:PORT` (it takes about 2-3 minutes; run it in the background and wait for it).
- Check your three changes yourself with `curl` against your running server.
- Other agents run their own servers on the same machine at the same time: start your server in the background,
  remember its PID, and stop ONLY that PID (never pkill, killall or broad patterns). Stop your server when you are done.
- Write EDITLOG.md in your work dir: one line per build attempt that failed (the error and what you changed),
  then the final suite result.

## Change requests

### C1. Pagination cap
`GET /api/articles` and `GET /api/articles/feed`: if the `limit` query parameter is greater than 50, use 50.
If `limit` is missing, not a number, or less than 1, use the default 20. (`offset` is unchanged.)

### C2. New endpoint: popular tags
`GET /api/tags/popular` (no authentication needed) returns
`{"tags":[{"tag":"dragons","count":2},{"tag":"angular","count":1}]}`:
every tag used by at least one article, with `count` = the number of articles that have that tag,
sorted by `count` descending, then by `tag` ascending. Optional query parameter `n` (default 10) is the maximum
number of entries returned. With no articles it returns `{"tags":[]}`. `GET /api/tags` is unchanged.

### C3. Length limits on articles
On create (`POST /api/articles`) and update (`PUT /api/articles/:slug`):
- a `title` longer than 120 characters returns 422 `{"errors":{"title":["is too long"]}}`;
- a `body` longer than 10000 characters returns 422 `{"errors":{"body":["is too long"]}}`.
Nothing is stored or changed when this happens. All existing validations stay as they are.

## Report
When you finish, report: whether the suite passes, the files you changed, and anything that was hard to find or change.
