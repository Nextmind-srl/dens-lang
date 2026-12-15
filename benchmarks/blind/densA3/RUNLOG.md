# Run log

## Build errors before first suite run
- unrecognized directive on 'F withBody(m:map[string]any,...)->map[string]any': switched to Dens map type {s:any}
- invalid guard branch with pipeline in listArticles: replaced the guard lines with one filtered pipeline (isFavBy inside ?())
- FAIL with non-literal message (422 field + ": ..."): changed to FAIL cond => HTTPErr(422, ...)
- AUTH ctx.UserId is a string, AUTH.sign takes string uid: added uid(ctx) helper with Atoi and Itoa in sign

## Suite runs
- Attempt 1: 157/157, no fixes needed after build errors above
