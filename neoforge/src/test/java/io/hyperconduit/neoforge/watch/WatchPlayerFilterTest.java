package io.hyperconduit.neoforge.watch;

import net.minecraft.commands.CommandSource;
import net.minecraft.commands.CommandSourceStack;
import net.minecraft.network.chat.Component;
import net.minecraft.world.phys.Vec2;
import net.minecraft.world.phys.Vec3;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

/** Player-name filtering for {@code /hyperconduit watch <player>}. */
class WatchPlayerFilterTest {

    @Test
    void noFilterMatchesEveryPlayer() {
        WatchSubscription subscription = new WatchSubscription(stack(new FakeSource()), null);

        assertNull(subscription.playerFilter());
        assertTrue(subscription.matches("Alice"));
        assertTrue(subscription.matches("Bob"));
        assertTrue(subscription.matches(null));
    }

    @Test
    void namedFilterIsCaseInsensitiveAndExcludesOthers() {
        WatchSubscription subscription = new WatchSubscription(stack(new FakeSource()), "Alice");

        assertTrue(subscription.matches("alice"));
        assertTrue(subscription.matches("ALICE"));
        assertFalse(subscription.matches("Bob"));
        assertFalse(subscription.matches(null));
    }

    @Test
    void blankFilterFallsBackToWholeServer() {
        WatchSubscription subscription = new WatchSubscription(stack(new FakeSource()), "   ");

        assertNull(subscription.playerFilter());
        assertTrue(subscription.matches("Anyone"));
    }

    private static CommandSourceStack stack(CommandSource source) {
        return new CommandSourceStack(source, Vec3.ZERO, Vec2.ZERO, null, 2,
                "Server", Component.literal("Server"), null, null);
    }

    private static final class FakeSource implements CommandSource {

        @Override
        public void sendSystemMessage(Component message) {
        }

        @Override
        public boolean acceptsSuccess() {
            return true;
        }

        @Override
        public boolean acceptsFailure() {
            return true;
        }

        @Override
        public boolean shouldInformAdmins() {
            return false;
        }
    }
}
