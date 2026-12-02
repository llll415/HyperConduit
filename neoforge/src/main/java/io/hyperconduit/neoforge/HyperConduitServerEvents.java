package io.hyperconduit.neoforge;

import com.mojang.brigadier.Command;
import com.mojang.brigadier.arguments.StringArgumentType;
import io.hyperconduit.mod.bridge.CompressionText;
import io.hyperconduit.mod.bridge.ServerTunnelController;
import io.hyperconduit.mod.bridge.TelemetryText;
import io.hyperconduit.mod.bridge.TunnelMetrics;
import io.hyperconduit.mod.config.HyperConduitConfig;
import io.hyperconduit.mod.probe.TunnelListenerState;
import io.hyperconduit.neoforge.command.TunnelConfigCommands;
import io.hyperconduit.neoforge.command.TunnelProcessCommands;
import io.hyperconduit.neoforge.watch.CommandWatchKeys;
import io.hyperconduit.neoforge.watch.WatchKey;
import io.hyperconduit.neoforge.watch.WatchRegistry;
import io.hyperconduit.neoforge.watch.WatchSubscription;
import io.hyperconduit.sidecar.TelemetrySnapshot;
import io.hyperconduit.sidecar.TunnelAttributes;
import io.netty.channel.Channel;
import io.netty.channel.local.LocalChannel;
import net.minecraft.commands.CommandSourceStack;
import net.minecraft.commands.Commands;
import net.minecraft.network.chat.Component;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.level.ServerPlayer;
import net.neoforged.bus.api.SubscribeEvent;
import net.neoforged.neoforge.event.RegisterCommandsEvent;
import net.neoforged.neoforge.event.server.ServerStoppingEvent;
import net.neoforged.neoforge.event.tick.ServerTickEvent;
import net.neoforged.fml.common.EventBusSubscriber;

import java.net.InetSocketAddress;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Objects;

@EventBusSubscriber(modid = "hyperconduit")
public final class HyperConduitServerEvents {

    private static final WatchRegistry<WatchKey, WatchSubscription> WATCHERS = new WatchRegistry<>();
    private static int watchTicks;

    private HyperConduitServerEvents() {
    }

    @SubscribeEvent
    public static void onServerStopping(ServerStoppingEvent event) {
        // The listener mixin owns the sidecar processes and backend sockets.
        WATCHERS.clear();
        watchTicks = 0;
    }

    @SubscribeEvent
    public static void registerCommands(RegisterCommandsEvent event) {
        event.getDispatcher().register(Commands.literal("hyperconduit")
                .requires(source -> source.hasPermission(2))
                .then(Commands.literal("status").executes(context ->
                        sendStatus(context.getSource().getServer(), context.getSource())))
                .then(Commands.literal("watch")
                        .executes(context -> startWatch(context.getSource(), null))
                        .then(Commands.literal("stop").executes(context ->
                                stopWatch(context.getSource())))
                        .then(Commands.argument("player", StringArgumentType.word())
                                .executes(context -> startWatch(context.getSource(),
                                        StringArgumentType.getString(context, "player")))))
                .then(TunnelConfigCommands.branch()
                        .then(TunnelProcessCommands.status())
                        .then(TunnelProcessCommands.restart())));
    }

    @SubscribeEvent
    public static void updateWatchers(ServerTickEvent.Post event) {
        WATCHERS.removeIf((key, subscription) ->
                CommandWatchKeys.shouldDrop(key, subscription.source()));
        if (WATCHERS.isEmpty()) {
            watchTicks = 0;
            return;
        }
        if (++watchTicks < 20) return;
        watchTicks = 0;
        for (Map.Entry<WatchKey, WatchSubscription> watcher : WATCHERS.snapshot()) {
            WatchSubscription subscription = watcher.getValue();
            List<String> lines = subscription.playerFilter() == null
                    ? statusLines(event.getServer(), true, Integer.MAX_VALUE)
                    : statusLines(event.getServer(), true, Integer.MAX_VALUE,
                            subscription.playerFilter());
            for (String line : lines) {
                subscription.source().sendSuccess(() -> Component.literal(line), false);
            }
        }
    }

    private static int startWatch(CommandSourceStack source, String playerFilter) {
        String filter = playerFilter == null || playerFilter.isBlank() ? null : playerFilter;
        WATCHERS.put(CommandWatchKeys.of(source), new WatchSubscription(source, filter));
        String scope = filter == null ? "" : "（仅 " + filter + "）";
        source.sendSuccess(() -> Component.literal(
                "[HyperConduit] 已开始每秒输出实时状态" + scope
                        + "；使用 /hyperconduit watch stop 停止。"), false);
        return Command.SINGLE_SUCCESS;
    }

    private static int stopWatch(CommandSourceStack source) {
        WATCHERS.remove(CommandWatchKeys.of(source));
        source.sendSuccess(() -> Component.literal("[HyperConduit] 已停止实时状态输出。"), false);
        return Command.SINGLE_SUCCESS;
    }

    private static int sendStatus(MinecraftServer server, CommandSourceStack source) {
        for (String line : statusLines(server, true, Integer.MAX_VALUE)) {
            source.sendSuccess(() -> Component.literal(line), false);
        }
        return Command.SINGLE_SUCCESS;
    }

    /** Unlimited command output without peer addresses. */
    public static List<String> statusLines(MinecraftServer server) {
        return statusLines(server, false, Integer.MAX_VALUE, null);
    }

    /**
     * @param showSources true for command/watch output; F3 never shows peer addresses.
     * @param maxLines    positive to cap the total line count to the available F3 height;
     *                    {@link Integer#MAX_VALUE} means unlimited.
     */
    public static List<String> statusLines(MinecraftServer server, boolean showSources, int maxLines) {
        return statusLines(server, showSources, maxLines, null);
    }

    /**
     * @param playerFilter when non-null, only that player's block is emitted and the config header
     *                     is omitted, so a filtered watch does not repeat static configuration.
     */
    public static List<String> statusLines(MinecraftServer server, boolean showSources, int maxLines,
                                           String playerFilter) {
        List<String> lines = new ArrayList<>();
        if (playerFilter == null) {
            lines.add("§b[HyperConduit]§r §a服务端§r");
            lines.add("§f策略：§r" + configStatus(configFor(server)));
        }
        if (server == null) {
            if (playerFilter == null) lines.add("§f连接：§r隧道 0 | 原版 TCP 0");
            return lines;
        }

        int tunnels = 0;
        int vanilla = 0;
        boolean foundFilter = false;
        List<List<String>> blocks = new ArrayList<>();
        for (ServerPlayer player : server.getPlayerList().getPlayers()) {
            Channel channel = player.connection.getConnection().channel();
            if (channel == null || !channel.isActive()) continue;
            // The integrated server's own player is an in-memory LocalChannel. It is not a
            // remote connection, so it must never be listed or counted as a host.
            if (channel instanceof LocalChannel) continue;
            String name = player.getGameProfile().getName();
            if (!WatchSubscription.matches(playerFilter, name)) continue;
            foundFilter = true;

            String sourceSuffix = showSources
                    ? " | §7源 " + sourceAddress(channel.attr(TunnelAttributes.PEER).get()) + "§r"
                    : "";
            TelemetrySnapshot.Connection metrics = TunnelMetrics.connection(channel);
            if (Boolean.TRUE.equals(channel.attr(TunnelAttributes.TUNNEL).get())) {
                tunnels++;
                List<String> block = new ArrayList<>();
                block.add("§f[" + name + "]§r §a隧道§r §7"
                        + TelemetryText.compressionLabel(metrics) + "§r" + sourceSuffix);
                block.add("§7  传输：§r" + TelemetryText.transport(metrics, false));
                block.add("§7  延迟：§r" + TelemetryText.latency(metrics));
                String ratio = TelemetryText.compressionRatio(metrics, false);
                if (ratio != null) block.add("§7  压缩率：§r" + ratio);
                String codec = TelemetryText.codecP95(metrics, showSources);
                if (codec != null) block.add("§7  编解码 P95：§r" + codec);
                blocks.add(block);
            } else {
                vanilla++;
                blocks.add(List.of("§f[" + name + "]§r §7原版 TCP§r" + sourceSuffix));
            }
        }

        if (playerFilter != null && !foundFilter) {
            return List.of("§b[HyperConduit]§r §7未找到玩家 " + playerFilter + "§r");
        }
        if (playerFilter == null) {
            lines.add("§f连接：§r隧道 " + tunnels + " | 原版 TCP " + vanilla);
        }
        appendBlocks(lines, blocks, maxLines);
        return lines;
    }

    static void appendBlocks(List<String> lines, List<List<String>> blocks, int maxLines) {
        if (maxLines == Integer.MAX_VALUE) {
            for (List<String> block : blocks) lines.addAll(block);
            return;
        }
        if (maxLines <= 0) {
            lines.clear();
            return;
        }
        if (lines.size() > maxLines) {
            lines.subList(maxLines, lines.size()).clear();
        }
        int total = lines.size();
        for (List<String> block : blocks) total += block.size();
        boolean needHint = total > maxLines;
        int budget = needHint ? maxLines - 1 : maxLines;
        int omitted = 0;
        for (int index = 0; index < blocks.size(); index++) {
            List<String> block = blocks.get(index);
            if (lines.size() + block.size() > budget) {
                omitted = blocks.size() - index;
                break;
            }
            lines.addAll(block);
        }
        if (omitted > 0) {
            while (lines.size() + 1 > maxLines && !lines.isEmpty()) {
                lines.remove(lines.size() - 1);
            }
            lines.add("§7[HyperConduit] 已省略 " + omitted + " 名玩家§r");
        }
    }

    private static HyperConduitConfig configFor(MinecraftServer server) {
        if (server != null && server.getConnection() instanceof TunnelListenerState state) {
            return state.hyperconduit$controllers().stream()
                    .map(ServerTunnelController::runningConfig)
                    .filter(Objects::nonNull)
                    .findFirst().orElse(null);
        }
        return null;
    }

    private static String sourceAddress(InetSocketAddress peer) {
        if (peer == null) return "未知";
        return peer.getAddress() == null ? peer.getHostString() : peer.getAddress().getHostAddress();
    }

    private static String configStatus(HyperConduitConfig config) {
        if (config == null) return "未运行";
        if (!config.enabled) return "已禁用";
        return "已启用 | " + (config.disableBrutal ? "Brutal 禁用" : "允许协商 Brutal")
                + " | 原版 TCP " + (config.disableVanillaTcp ? "禁止" : "允许")
                + " | " + CompressionText.describe(config.compressionAlgorithm,
                config.compressionPreset);
    }
}
