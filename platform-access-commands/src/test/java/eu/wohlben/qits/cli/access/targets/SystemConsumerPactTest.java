package eu.wohlben.qits.cli.access.targets;

import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliPactTest;

/**
 * The consumer half of the qits-system contract (qits-2942): {@link SystemContract}'s rows against pact
 * mock servers, and {@code pacts/qits-platform-access-monorepo_qits-system-goservice.json}. See {@link
 * CliPactTest}.
 */
class SystemConsumerPactTest extends CliPactTest {

    @Override
    protected CliPact contract() {
        return SystemContract.CONTRACT;
    }
}
