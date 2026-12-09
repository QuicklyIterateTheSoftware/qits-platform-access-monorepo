package eu.wohlben.qits.cli.access.projects;

import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliPactTest;

/** The consumer half of the qits-release contract: {@link ReleaseContract}'s rows. See {@link CliPactTest}. */
class ReleaseConsumerPactTest extends CliPactTest {

    @Override
    protected CliPact contract() {
        return ReleaseContract.CONTRACT;
    }
}
