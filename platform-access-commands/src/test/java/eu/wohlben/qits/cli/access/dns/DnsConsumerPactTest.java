package eu.wohlben.qits.cli.access.dns;

import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliPactTest;

/** The consumer half of the qits-dns contract: {@link DnsContract}'s rows. See {@link CliPactTest}. */
class DnsConsumerPactTest extends CliPactTest {

    @Override
    protected CliPact contract() {
        return DnsContract.CONTRACT;
    }
}
