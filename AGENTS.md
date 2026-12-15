# Switchboard bug fixes

Before changing behavior to fix a defect, read and follow
[Switchboard red-green](.agents/skills/switchboard-red-green/SKILL.md).
This applies to delegated fixes and regressions discovered during other work.
Require a failing behavioral test before the fix, keep it in the normal suite,
and report the red and green evidence. Pass these requirements and commands
directly to workers that cannot read the skill.

## Commit completed milestones

Commit each completed milestone, such as a feature or bug fix, as soon as
the relevant checks pass. Do this without waiting for a separate request.
Include the related tests and documentation in the same commit. Review the
staged diff and leave unrelated work untouched. If a check fails, report
the blocker and finish verification before committing. Push only when asked.
