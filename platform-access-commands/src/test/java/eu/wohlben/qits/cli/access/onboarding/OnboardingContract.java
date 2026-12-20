package eu.wohlben.qits.cli.access.onboarding;

import com.fasterxml.jackson.databind.JsonNode;
import eu.wohlben.qits.cli.access.contracts.CliPact;
import eu.wohlben.qits.cli.access.contracts.CliRow;
import eu.wohlben.qits.cli.access.contracts.Reached;
import eu.wohlben.qits.cli.access.platform.CliFailure;
import eu.wohlben.qits.cli.access.platform.PlatformClient;
import eu.wohlben.qits.pact.consumer.GoldenMasters.Operation;

import java.util.List;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/**
 * <b>What {@code qits onboarding} asks qits-onboarding, and why</b> (qits-4233, epic qits-2749),
 * written to {@code pacts/qits-platform-access-monorepo_qits-onboarding-goservice.json} from the
 * {@code qits-onboarding-golden-masters} the root pom pins.
 * <p>
 * The admin's four doors through {@link OnboardingApi}, with a bearer: mint in {@code no onboarding
 * tokens}, list, revoke and audit in {@code an active device token}, and revoke's two refusals. A
 * null in the recording (a token never redeemed has no {@code redeemedAt}, an audit entry no {@code
 * reason}) cannot be bound, so the tables read those where they are and no row binds them.
 * <p>
 * The join's redeem through {@link OnboardingPublicApi}, with no bearer, in the device token states.
 * The CLI names itself ({@code client: qits-cli}), which the pinned recordings hold only for the qits
 * app, in a state of its own; each redeem row therefore sends the recorded body with that member
 * added ({@link CliRow#sendsWith}), in the plain device states. The join passes {@code peerId},
 * {@code tunnelIp} and the whole {@code edge} to the companion's configure, which reads the edge's
 * fields; {@code routedCidrs} is there only once the gateway routes networks, so it is not bound.
 */
public final class OnboardingContract {

    static final String NO_TOKENS = "no onboarding tokens";
    static final String ACTIVE = "an active device token";
    static final String REVOKED = "a revoked device token";
    static final String NO_SUCH_TOKEN = "no token with the given id";
    static final String TO_REDEEM = "an active device token to redeem";
    static final String NAME_TAKEN = "an active device token whose name network-access holds";
    static final String NO_EDGE = "an active device token while no edge has reported itself";

    private static final CliPact BASE = CliPact.of("qits-onboarding-goservice", "qits-onboarding");

    @FunctionalInterface
    interface Call {
        void run(OnboardingApi api, Operation recorded) throws Exception;
    }

    @FunctionalInterface
    interface PublicCall {
        void run(OnboardingPublicApi api, Operation recorded) throws Exception;
    }

    private static CliRow.Call api(Call call) {
        return (url, recorded) -> call.run(new OnboardingApi(new PlatformClient(Reached.CREDENTIAL), url), recorded);
    }

    private static CliRow.Call anonymous(PublicCall call) {
        return (url, recorded) -> call.run(new OnboardingPublicApi(url + "/onboarding"), recorded);
    }

    private static final Call MINT = (api, recorded) -> {
        JsonNode body = recorded.body();
        JsonNode minted = api.mint(body.path("kind").asText(), body.path("label").asText(), body.path("ttl").asText(),
                null, null);
        assertThat(OnboardingCommand.text(minted, "token")).startsWith("qits_onb_");
        assertThat(OnboardingCommand.text(minted, "pageUrl")).isNotBlank();
        assertThat(OnboardingCommand.text(minted, "line")).isNotBlank();
        assertThat(OnboardingCommand.text(minted, "expiresAt")).isNotBlank();
    };

    private static final Call LIST = (api, recorded) -> {
        JsonNode tokens = api.tokens("ACTIVE", "DEVICE", null).path("tokens");
        assertThat(tokens).isNotEmpty().allSatisfy(t -> {
            assertThat(OnboardingCommand.text(t, "id")).isNotBlank();
            assertThat(OnboardingCommand.text(t, "state")).isEqualTo("ACTIVE");
        });
    };

    private static final Call REVOKE = (api, recorded) -> {
        JsonNode revoked = api.revoke(recorded.params().get("tokenId"));
        assertThat(OnboardingCommand.text(revoked, "state")).isEqualTo("REVOKED");
        assertThat(OnboardingCommand.text(revoked, "id")).isNotBlank();
    };

    private static Call revokeRefused(int status) {
        return (api, recorded) -> assertThatThrownBy(() -> api.revoke(recorded.params().get("tokenId")))
                .isInstanceOfSatisfying(CliFailure.class, f -> assertThat(f.status()).isEqualTo(status));
    }

    private static final Call AUDIT = (api, recorded) -> {
        JsonNode entries = api.audit(recorded.params().get("tokenId"), null).path("entries");
        assertThat(entries).isNotEmpty().allSatisfy(e -> {
            assertThat(OnboardingCommand.text(e, "operation")).isNotBlank();
            assertThat(OnboardingCommand.text(e, "outcome")).isNotBlank();
        });
    };

    private static final PublicCall REDEEM = (api, recorded) -> {
        JsonNode body = recorded.body();
        JsonNode answer = api.redeem(recorded.params().get("token"), body.path("publicKey").asText(),
                body.path("name").asText(), OnboardingPublicApi.CLIENT);
        assertThat(answer.path("peerId").asText()).isNotBlank();
        assertThat(answer.path("edge").path("publicKey").asText()).isNotBlank();
        assertThat(answer.path("next").path("idp").asText()).isNotBlank();
    };

    private static PublicCall redeemRefused(int status) {
        return (api, recorded) -> {
            JsonNode body = recorded.body();
            String token = recorded.params().getOrDefault("token", body.path("token").asText());
            assertThatThrownBy(() -> api.redeem(token, body.path("publicKey").asText(), body.path("name").asText(),
                    OnboardingPublicApi.CLIENT))
                    .isInstanceOfSatisfying(CliFailure.class, f -> {
                        assertThat(f.status()).isEqualTo(status);
                        assertThat(f.getMessage()).doesNotContain(token);
                    });
        };
    }

    private static final String EDGE = "edge.%s";

    static final List<CliRow> ROWS = List.of(
            row("qits onboarding tokens mint", NO_TOKENS, "mintToken", "mint", MINT)
                    .consumes("id", "kind", "token", "pageUrl", "line", "expiresAt")
                    .request("POST /onboarding/api/tokens"),
            row("qits onboarding tokens list", ACTIVE, "listTokens", "tokens", LIST)
                    .consumes("tokens[].id", "tokens[].label", "tokens[].kind", "tokens[].state",
                            "tokens[].mintedBy", "tokens[].mintedAt", "tokens[].expiresAt")
                    .request("GET /onboarding/api/tokens"),
            row("qits onboarding tokens revoke", ACTIVE, "revokeToken", "revoke", REVOKE)
                    .consumes("id", "label", "state")
                    .request("DELETE /onboarding/api/tokens/{tokenId}"),
            row("qits onboarding tokens revoke", REVOKED, "revokeToken", "revoke", revokeRefused(409))
                    .request("DELETE /onboarding/api/tokens/{tokenId}"),
            row("qits onboarding tokens revoke", NO_SUCH_TOKEN, "revokeToken", "revoke", revokeRefused(404))
                    .request("DELETE /onboarding/api/tokens/{tokenId}"),
            row("qits onboarding audit", ACTIVE, "listAudit", "audit", AUDIT)
                    .consumes("entries[].at", "entries[].operation", "entries[].outcome", "entries[].kind",
                            "entries[].tokenId", "entries[].actor")
                    .request("GET /onboarding/api/audit"),
            redeem(TO_REDEEM, REDEEM)
                    .consumes("peerId", "tunnelIp", EDGE.formatted("publicKey"), EDGE.formatted("publicAddress"),
                            EDGE.formatted("listenPort"), EDGE.formatted("dnsAddress"), EDGE.formatted("tunnelCidr"),
                            EDGE.formatted("mtu"), EDGE.formatted("domain"), "next.idp"),
            redeem(NO_TOKENS, redeemRefused(403)),
            redeem(NAME_TAKEN, redeemRefused(409)),
            redeem(NO_EDGE, redeemRefused(503)));

    public static final CliPact CONTRACT = BASE.client(OnboardingApi.class).client(OnboardingPublicApi.class)
            .rows(ROWS);

    private static CliRow row(String command, String state, String operationId, String method, Call call) {
        return CliRow.of(command, state, operationId, "OnboardingApi#" + method, api(call));
    }

    private static CliRow redeem(String state, PublicCall call) {
        return CliRow.of("qits onboarding", state, "redeemToken", "OnboardingPublicApi#redeem", anonymous(call))
                .sendsWith("client", OnboardingPublicApi.CLIENT)
                .request("POST /onboarding/redeem");
    }

    private OnboardingContract() {
    }
}
