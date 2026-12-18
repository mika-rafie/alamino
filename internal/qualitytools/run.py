"""Start one of the quality tools alamino carries, from the folder of this file.

alamino runs it as

    python -I run.py <tool> [--files-from <file>] [argument ...]

where <tool> is crapper, dryer or mutator. -I keeps the tool from reading the
PYTHON* variables of the person and from importing a module of the folder it
runs in, which is the project's. --files-from names a file of paths, one per
line, that are given to the tool after its other arguments, because a project
can have more files than a command line holds. A path that starts with a dash
is given as ./path, since none of the tools reads -- and each would take it
for an option.
"""

import os
import runpy
import sys

TOOLS = ("crapper", "dryer", "mutator")


def as_file(path: str) -> str:
    """A path from the top of the tree, written so no tool reads it as an option."""
    return "./" + path if path.startswith("-") else path


def main() -> int:
    args = sys.argv[1:]
    if not args or args[0] not in TOOLS:
        sys.stderr.write("usage: run.py {crapper,dryer,mutator} [--files-from FILE] [argument ...]\n")
        return 1
    tool, rest = args[0], args[1:]
    if rest[:1] == ["--files-from"]:
        if len(rest) < 2:
            sys.stderr.write("--files-from needs a file\n")
            return 1
        with open(rest[1], encoding="utf-8") as listing:
            files = [as_file(line.rstrip("\r\n")) for line in listing if line.strip()]
        rest = rest[2:] + files
    sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
    sys.argv = [tool, *rest]
    runpy.run_module(tool, run_name="__main__", alter_sys=True)
    return 0


if __name__ == "__main__":
    sys.exit(main())
