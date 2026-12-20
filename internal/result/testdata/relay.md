# src: Keep the total of the cart when an item is removed

## Intent

```text
The total of the cart goes back to zero when an item is removed.
It should keep the sum of the items left.
```

## What Changed

A summary drafted from the final diff:

```text
- The cart keeps its total when an item goes.
- The money helpers round once.
```

## Risk Assessment

- Size: 7 files changed (1 binary), 58 lines added and 15 deleted.
- Areas, by the folder at the top of each changed file:
  - `src`: 2 files
  - the top level: 1 file
  - `docs`: 1 file
  - `features`: 1 file
  - `tests`: 1 file
  - `web`: 1 file
- Files changed only by roles after `maker`: 2.
  - `src/money.py`, by `Polisher`
  - `web/Cart.jsx`, by `Polisher`
- Scores that got worse or were not taken again:
  - Functions above CRAP 10: 1 before, 2 after
  - Coverage: 75.0% before, 73.4% after
- Surviving mutants: 3 in 2 functions.
  - `src/cart.py:14` `total`: 2 lived, 5 killed
  - `web/Cart.jsx:7` `Cart`: 1 lived, 2 killed
- Checks that did not pass: 1.
  - lint `pnpm lint` in `web`: failed with exit code 1 after 3.1s

## Testing

The app ran the recipe on the final commit, `0123456789ab`:

- install `pip install -r requirements.txt` in `.`: passed after 7.7s
- test `pytest -q` in `.`: passed after 1m4.2s
- lint `pnpm lint` in `web`: failed with exit code 1 after 3.1s

The quality tools: `crapper` passed, `dryer` passed, `mutator` passed.

The scores of the commit the card started from, `fedcba987654`, and of the final commit:

| Score | Before | After |
| --- | ---: | ---: |
| Functions scored | 120 | 120 |
| Worst CRAP score | 9.0 | 8.5 |
| Functions above CRAP 10 | 1 | 2 |
| Pairs of functions alike | 4 | 4 |
| Mutants killed | 35 | 40 |
| Mutants that lived | 2 | 3 |
| Coverage | 75.0% | 73.4% |

## Pipeline

The card went down the pack `relay`, chosen for this task over `pair`, the one recommended for the project.
The recommendation was made from the structure survey alone, because the agent call failed.
The reasons recorded with the recommendation:

```text
A small utility: one Python package and one page.
No business rule needs an acceptance test.
```

What each role did, in the order of the pack:

- `scout`, with `claude`: 1 commit, 0 audits, 117,000 tokens in and 900 out, 4m12s.
- `maker`, with `claude`: 2 commits, 1 audit, 234,000 tokens in and 1,800 out, 8m12s.
- `Polisher`, with `claude`: 3 commits, 2 audits, 351,000 tokens in and 2,700 out, 12m12s.
- `warden`, with `claude`: 4 commits, 3 audits, 468,000 tokens in and 3,600 out, 16m12s.
- `closer`, with `claude`: 5 commits, 4 audits, tokens not recorded, 20m12s.
