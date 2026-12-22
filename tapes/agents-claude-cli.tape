# What Claude Code runs. Both answer from a cache, which a run in the background fills: here --refresh does.
state a bug ticket in detail
$ export XDG_CACHE_HOME=$HOME/.cache; qits agents claude hook work-links --refresh; echo '{"message_id": "m", "index": 0, "delta": "See contract-00000001-9."}' | qits agents claude hook work-links
$ echo '{"type": "assistant", "message": {"content": [{"type": "text", "text": "I look at contract-00000001-9."}]}}' > session.jsonl
$ export XDG_CACHE_HOME=$HOME/.cache; qits agents claude statusline work-items --refresh=contract-00000001-9; echo "{\"transcript_path\": \"$HOME/session.jsonl\"}" | qits agents claude statusline work-items
