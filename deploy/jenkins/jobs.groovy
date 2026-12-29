// The two pipelines. Their steps are in the repository, so they change with the code.
folder('migration-rehearsal') {
  displayName('Migration Rehearsal')
  description('Checks every commit, and puts versions on the server.')
}

multibranchPipelineJob('migration-rehearsal/ci') {
  displayName('CI')
  description('Every check, for every commit on every branch.')
  branchSources {
    branchSource {
      source {
        github {
          id('migration-rehearsal')
          credentialsId('github')
          configuredByUrl(true)
          repositoryUrl('https://github.com/Chaitanya-NK/migration-rehearsal')
          repoOwner('Chaitanya-NK')
          repository('migration-rehearsal')
          traits {
            gitHubBranchDiscovery {
              strategyId(3) // all branches, also those with a pull request
            }
          }
        }
      }
    }
  }
  factory {
    workflowBranchProjectFactory {
      scriptPath('deploy/jenkins/ci.Jenkinsfile')
    }
  }
  triggers {
    periodicFolderTrigger {
      interval('1m') // GitHub cannot call a laptop, so Jenkins asks GitHub
    }
  }
  orphanedItemStrategy {
    discardOldItems {
      numToKeep(10)
    }
  }
}

pipelineJob('migration-rehearsal/production') {
  displayName('Production')
  description('Checks main, builds a version, waits for your approval, and puts it on the server.')
  parameters {
    choiceParam('BUMP', ['patch', 'minor', 'major'], 'What kind of version is this? v1.2.3 is major 1, minor 2, patch 3.')
    stringParam('EXISTING', '', 'To put an existing version on the server again, such as v0.1.0. Leave it empty for a new one.')
  }
  definition {
    cpsScm {
      scm {
        git {
          remote {
            url('https://github.com/Chaitanya-NK/migration-rehearsal.git')
            credentials('github')
          }
          branch('main')
        }
      }
      scriptPath('deploy/jenkins/production.Jenkinsfile')
      lightweight(true)
    }
  }
}
