## Language: Dens
The backend is written in Dens, a language that transpiles to Go. You have never seen it: learn it from these two files
(read them as often as you like): /home/claude/blind/docs_mod/DENS_MANUAL_WEB.md and /home/claude/blind/docs_mod/HELPDEV.md.
Work dir: /home/claude/edit/densE1 (the code is in realworld/*.dens).
Build (runs the inline TEST blocks too): `cd /home/claude/edit/densE1 && GOTOOLCHAIN=local /tmp/densx build realworld`
-> binary /home/claude/edit/densE1/.dens_build/realworld/realworld. Run it with `PORT=8411`. Port: 8411.
