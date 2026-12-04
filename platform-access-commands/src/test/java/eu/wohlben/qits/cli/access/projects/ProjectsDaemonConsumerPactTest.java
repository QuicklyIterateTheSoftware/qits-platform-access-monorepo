package eu.wohlben.qits.cli.access.projects;

import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliPactTest;

/**
 * The consumer half of the qits-projects-daemon contract: {@link ProjectsDaemonContract}'s rows, and
 * {@code pacts/qits-platform-access-monorepo_qits-projects-daemon.json}. See {@link CliPactTest}.
 */
class ProjectsDaemonConsumerPactTest extends CliPactTest {

    @Override
    protected CliPact contract() {
        return ProjectsDaemonContract.CONTRACT;
    }
}
