package io.hyperconduit.neoforge.watch;

import net.minecraft.commands.CommandSourceStack;

import java.util.Objects;

/**
 * One {@code /hyperconduit watch} subscription.
 *
 * <p>{@code playerFilter} is {@code null} for the original whole-server watch and otherwise holds
 * the requested player name. A filtered subscription emits only that player's block, without the
 * static config header. Repeated commands replace the previous subscription for the same key.
 */
public record WatchSubscription(CommandSourceStack source, String playerFilter) {

    public WatchSubscription {
        Objects.requireNonNull(source, "source");
        if (playerFilter != null && playerFilter.isBlank()) {
            playerFilter = null;
        }
    }

    public boolean matches(String playerName) {
        return matches(this.playerFilter, playerName);
    }

    /** {@code null} or blank means the whole server; names are compared case-insensitively. */
    public static boolean matches(String playerFilter, String playerName) {
        if (playerFilter == null || playerFilter.isBlank()) return true;
        return playerName != null && playerFilter.equalsIgnoreCase(playerName);
    }
}
