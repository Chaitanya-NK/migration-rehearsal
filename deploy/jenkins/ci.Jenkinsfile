// CI: every check, for every commit on every branch. GitHub shows the result.
pipeline {
  agent { label 'build' }

  options {
    disableConcurrentBuilds()
    buildDiscarder(logRotator(numToKeepStr: '20'))
    timeout(time: 60, unit: 'MINUTES')
    timestamps()
  }

  stages {
    stage('Checks') {
      steps {
        sh 'git clean -fdx --exclude=node_modules'
        script {
          load('deploy/jenkins/checks.groovy').run('v0.0.0-ci')
        }
      }
    }
  }
}
