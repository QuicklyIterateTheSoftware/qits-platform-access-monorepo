state a consumer whose ui interaction reaches two providers and an event
$ qits userflows trace --consumer qits-landing-app
$ qits userflows trace --consumer qits-landing-app -o json | head -n 25
$ qits userflows trace --consumer qits-landing-app --interaction no-such-interaction
