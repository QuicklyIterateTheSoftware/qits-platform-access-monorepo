package eu.wohlben.qits.cli.access.onboarding;

import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliPactTest;

/** The consumer half of the qits-onboarding contract: {@link OnboardingContract}'s rows. See {@link CliPactTest}. */
class OnboardingConsumerPactTest extends CliPactTest {

    @Override
    protected CliPact contract() {
        return OnboardingContract.CONTRACT;
    }
}
