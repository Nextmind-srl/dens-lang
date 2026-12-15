"""ctxpy: transitive closure of top-level Python definitions referenced from one function (same rule as dens context)."""
import ast
import sys

path, root = sys.argv[1], sys.argv[2]
src = open(path, encoding="utf-8").read()
tree = ast.parse(src)
defs = {}
for node in tree.body:
    if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
        defs[node.name] = node
    elif isinstance(node, ast.Assign):
        for t in node.targets:
            if isinstance(t, ast.Name):
                defs[t.id] = node
seen, order = set(), []


def visit(name):
    n = defs.get(name)
    if n is None or id(n) in seen:
        return
    seen.add(id(n))
    order.append(n)
    for sub in ast.walk(n):
        if isinstance(sub, ast.Name):
            visit(sub.id)
        elif isinstance(sub, ast.Attribute) and isinstance(sub.value, ast.Name):
            visit(sub.value.id)


visit(root)
for n in sorted(order, key=lambda n: n.lineno):
    start = min([d.lineno for d in getattr(n, "decorator_list", [])] + [n.lineno])
    print(ast.get_source_segment(src, n) if start == n.lineno else "\n".join(src.splitlines()[start - 1:n.end_lineno]))
    print()
