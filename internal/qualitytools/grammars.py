"""Fetch the grammars the quality tools parse with, and say which are there.

alamino runs it, in the environment of the tools, as

    python -I grammars.py [name ...]

with TREE_SITTER_LANGUAGE_PACK_CACHE_DIR set to a folder under its own home,
so the grammars are kept there and never in the cache folder of the person.
It fetches the grammars named, then prints, as a JSON list, every grammar the
folder holds.
"""

import json
import sys

import tree_sitter_language_pack as pack


def main() -> int:
    names = sys.argv[1:]
    if names:
        pack.download(names)
    print(json.dumps(sorted(pack.downloaded_languages())))
    return 0


if __name__ == "__main__":
    sys.exit(main())
