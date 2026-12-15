## Language: Dens
The backend is written in Dens, a language that transpiles to Go. You have never seen it: learn it from these two files
(read them as often as you like): /home/claude/blind/docs_mod/DENS_MANUAL_WEB.md and /home/claude/blind/docs_mod/HELPDEV.md.
Work dir: /home/claude/edit/densE3 (the code is in realworld/*.dens).
Build (runs the inline TEST blocks too): `cd /home/claude/edit/densE3 && GOTOOLCHAIN=local /tmp/densx build realworld`
-> binary /home/claude/edit/densE3/.dens_build/realworld/realworld. Run it with `PORT=8413`. Port: 8413.
