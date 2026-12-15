Build errors before first suite run:
- gofmt error main.dens:323: '??' inside ListenAndServe call args -> moved to separate 'port := os.Getenv("PORT") ?? "8112"' line
- go build: Fav has no field Id in listArticles favorited filter (.article == .id inside nested pipeline) -> precompute favArticles := favs | ?(slices.Contains(favIds, .user)) | @(.article) and use slices.Contains(favArticles, .id)

Attempt 1: 157/157 passed (all 13 folders). First run, no fixes needed after build.
