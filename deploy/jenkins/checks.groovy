// The checks that both pipelines run. Each one is a command of scripts/ci.sh.
def check(String name, String command) {
  stage(name) {
    sh "scripts/ci.sh ${command}"
  }
}

def run(String version) {
  try {
    check('Get dependencies', 'prepare')
    parallel(
      'Go': { check('Go', 'go') },
      'Web': { check('Web', 'web') },
      'Files': { check('Scripts and Terraform', 'files') },
      'Secrets': { check('Secrets in the history', 'secrets') }
    )
    check('Generated code', 'generated')
    check('Known vulnerabilities', 'vulnerabilities')
    check('Real rehearsals', 'integration')
    check('Build images', "images ${version}")
    check('Scan images', "scan ${version}")
  } finally {
    junit testResults: 'reports/*.xml', allowEmptyResults: true
  }
}

return this
