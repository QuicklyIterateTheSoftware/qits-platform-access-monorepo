state a published routes bundle with kinds and viewports
$ qits ui-builder routes --repository qits-landing-app
$ qits ui-builder freeze --repository qits-landing-app --screenshot "src/app/routes/projects/[slug]/repositories/project-repositories.page.browser.spec.ts/empty-desktop.html"
state a published contracts bundle with a golden-master index
$ qits ui-builder golden-masters --provider qits-githost
state a published contracts bundle with an entity map
$ qits ui-builder entities --provider qits-projects
