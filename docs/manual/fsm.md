# MODULE: FSM (states and validation)

```text
FSM Ticket(Open->Assigned|Closed,Assigned->Resolved|Open,Resolved->Closed) err="CONFLICT"
```
Generates a string type: each state is a Go constant whose value is its own name (`Open == "Open"`); `t.Valid() bool`;
`from.CanTransition(to) error` with text `"CONFLICT: invalid Ticket transition: <from> -> <to>"`. A state without `->` is terminal. State names are unique per module.
A `T` field of FSM type is checked by `Validate()` (`invalid <f> value: "<v>"`).

Constraint messages (`<f>` = field name as written; with `err="CODE"` they start with `"CODE: "`):
`[>N]` → `<f> must be > N`; `[A..B]` → `<f> out of range [A..B]: <v>`; `[len>N]` → `<f> length must be > N`; `[nonempty]` → `<f> cannot be empty`;
`[email]` → `invalid email for <f>: "<v>"`; `[A|B|C]` → `invalid <f>: "<v>"`. Validate() returns the first failure, in field order.

Walk a list of steps with `fold` (state carried from step to step):
```text
M tickets
FSM Ticket(Open->Assigned|Closed,Assigned->Resolved|Open,Resolved->Closed) err="CONFLICT"
F step(cur:Ticket,next:s)->?Ticket{
to := Ticket(next)
FAIL !to.Valid() => "CONFLICT: unknown state " + next
cur.CanTransition(to)!
R to
}
F replay(steps:[]s)->?Ticket{
R steps | fold(Open, step)!
}
TEST replay{
tk, err := replay([]string{"Assigned", "Resolved", "Closed"})
tk == Closed
err == nil
_, e2 := replay([]string{"Resolved"})
e2 != nil
}
```
