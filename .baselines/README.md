# .baselines

One small file for each picture of `tapes/`: `sha256:<hex> <bytes>`. The pictures are in the
repository `ci-baselines` of qits-artifacts. A release request shows them, before and after.

Only the platform's automation `cli-tapes` writes these files, after it has uploaded a picture.
It takes this folder as the sign to do so. See AGENTS.md, "The tapes".
