| class | the task | starts |
|---|---|---|
| `mechanical` | a rebase, a merge of main, rerunning checks | `sonnet` at `medium` |
| `routine` | building from a clear spec in one repository | `opus` at `high` |
| `critical` | building tooling every session runs through | `fable` at `high` |
| `design` | design only, where a miss becomes more work | `fable` at `xhigh` |
| `reviewer` | reviewing a critical pull request, in a fresh session | `fable` at `xhigh` |
| `coordinator` | a pass that reviews plans, settles finished work and merges | `fable` at `high` |

Every class starts in `auto`. The user's `[policy]` can change one: the dry
run's `launch_options` shows what starts.
