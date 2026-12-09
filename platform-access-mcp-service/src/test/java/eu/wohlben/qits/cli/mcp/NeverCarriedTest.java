package eu.wohlben.qits.cli.mcp;

import static org.junit.jupiter.api.Assertions.assertThrows;

import org.junit.jupiter.api.Test;

/**
 * What this service must never carry (see its pom.xml) stays off the class path, also when a
 * library brings it in. qits-certificates-client did, through qits-trust-core (qits-3258).
 */
class NeverCarriedTest {

    @Test
    void noOidcClientIsOnTheClassPath() {
        // It would let this service call the platform as itself rather than as its caller.
        assertThrows(
                ClassNotFoundException.class, () -> Class.forName("io.quarkus.oidc.client.OidcClients"));
    }

    @Test
    void noQuarkusPicocliIsOnTheClassPath() {
        assertThrows(
                ClassNotFoundException.class,
                () -> Class.forName("io.quarkus.picocli.runtime.annotations.TopCommand"));
    }
}
