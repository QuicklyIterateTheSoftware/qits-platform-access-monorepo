package eu.wohlben.qits.cli.access.githost;

import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliPactTest;

/** The consumer half of the qits-githost-goservice contract: {@link GithostContract}'s rows. See {@link CliPactTest}. */
class GithostConsumerPactTest extends CliPactTest {

    @Override
    protected CliPact contract() {
        return GithostContract.CONTRACT;
    }
}
