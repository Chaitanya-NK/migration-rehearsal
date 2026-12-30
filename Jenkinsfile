// Checked and deployed by the shared Jenkins: github.com/Chaitanya-NK/jenkins-shared-library
// CI runs these checks for every commit; Production runs them on main, then publishes the
// images and deploys them (scripts/ci.sh push, scripts/server.sh, scripts/smoke.sh).
@Library('pipelines') _

standardPipeline(
  site: 'rehearsal.chaitanya-nk.com',
  checks: [
    [name: 'Get dependencies', run: 'scripts/ci.sh prepare'],
    [parallel: [
      'Go': 'scripts/ci.sh go',
      'Web': 'scripts/ci.sh web',
      'Scripts and Terraform': 'scripts/ci.sh files',
      'Secrets in the history': 'scripts/ci.sh secrets',
    ]],
    [name: 'Generated code', run: 'scripts/ci.sh generated'],
    [name: 'Known vulnerabilities', run: 'scripts/ci.sh vulnerabilities'],
    [name: 'Real rehearsals', run: 'scripts/ci.sh integration'],
    [name: 'Build images', run: 'scripts/ci.sh images "$VERSION"', images: true],
    [name: 'Scan images', run: 'scripts/ci.sh scan "$VERSION"', images: true],
  ],
)
