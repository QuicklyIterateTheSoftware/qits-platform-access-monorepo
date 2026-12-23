state a toggle is declared, asked by an admin
$ qits toggles list
$ qits toggles show toggles-smoke
$ echo '{"version": 0, "rules": []}' | qits toggles set-rules toggles-smoke
state a toggle's rules changed since an admin read them
$ echo '{"version": 0, "rules": []}' | qits toggles set-rules toggles-smoke
state a toggle slug is not declared
$ qits toggles show no-such-toggle
