package io.hyperconduit.neoforge.client;

import com.mojang.brigadier.Command;
import io.hyperconduit.mod.config.ConfigErrorText;
import io.hyperconduit.mod.config.ConfigHolder;
import io.hyperconduit.mod.config.HyperConduitConfig;
import io.hyperconduit.mod.bridge.TunnelMetrics;
import io.hyperconduit.mod.bridge.TelemetryText;
import io.hyperconduit.neoforge.HyperConduitServerEvents;
import io.hyperconduit.sidecar.TunnelAttributes;
import net.minecraft.client.Minecraft;
import net.minecraft.client.gui.components.Button;
import net.minecraft.client.gui.screens.Screen;
import net.minecraft.client.gui.screens.ShareToLanScreen;
import net.minecraft.client.gui.screens.multiplayer.JoinMultiplayerScreen;
import net.minecraft.commands.Commands;
import net.minecraft.network.Connection;
import net.minecraft.network.chat.Component;
import net.neoforged.api.distmarker.Dist;
import net.neoforged.bus.api.SubscribeEvent;
import net.neoforged.neoforge.client.event.ClientPlayerNetworkEvent;
import net.neoforged.neoforge.client.event.CustomizeGuiOverlayEvent;
import net.neoforged.neoforge.client.event.RegisterClientCommandsEvent;
import net.neoforged.neoforge.client.event.ScreenEvent;
import net.neoforged.fml.common.EventBusSubscriber;

import java.util.ArrayList;
import java.util.List;

@EventBusSubscriber(modid = "hyperconduit", value = Dist.CLIENT)
public final class HyperConduitClientEvents {

    private HyperConduitClientEvents() {
    }

    @SubscribeEvent
    public static void addScreenControls(ScreenEvent.Init.Post event) {
        Screen screen = event.getScreen();
        if (screen instanceof JoinMultiplayerScreen) {
            event.addListener(Button.builder(Component.literal("HyperConduit…"), button ->
                            Minecraft.getInstance().setScreen(new HyperConduitConfigScreen(screen)))
                    .bounds(6, 6, 110, 20).build());
        } else if (screen instanceof ShareToLanScreen) {
            event.addListener(Button.builder(Component.literal("HyperConduit 主机设置…"), button ->
                            Minecraft.getInstance().setScreen(new HyperConduitConfigScreen(screen)))
                    .bounds(6, 6, 150, 20).build());
        }
    }

    @SubscribeEvent
    public static void addDebugText(CustomizeGuiOverlayEvent.DebugText event) {
        Minecraft minecraft = Minecraft.getInstance();
        if (minecraft.hasSingleplayerServer()) {
            int available = availableLines(event, minecraft);
            if (available > 0) {
                event.getLeft().addAll(HyperConduitServerEvents.statusLines(
                        minecraft.getSingleplayerServer(), false, available));
            }
            return;
        }
        Connection connection = activeConnection();
        var running = connection == null || connection.channel() == null ? null
                : connection.channel().attr(TunnelMetrics.RUNNING_CONFIG).get();
        event.getLeft().addAll(clientStatusLines(connection, running, false));
    }

    /** Leaves one spare line so the overlay never grows past the scaled GUI height. */
    private static int availableLines(CustomizeGuiOverlayEvent.DebugText event, Minecraft minecraft) {
        int lineHeight = minecraft.font == null ? 9 : Math.max(1, minecraft.font.lineHeight);
        int total = minecraft.getWindow().getGuiScaledHeight() / lineHeight;
        return Math.max(0, total - event.getLeft().size() - 1);
    }

    @SubscribeEvent
    public static void registerClientCommands(RegisterClientCommandsEvent event) {
        event.getDispatcher().register(Commands.literal("hyperconduit")
                .then(Commands.literal("status").executes(context -> {
                    var localServer = Minecraft.getInstance().getSingleplayerServer();
                    if (localServer != null) {
                        localServer.execute(() -> {
                            for (String line : HyperConduitServerEvents.statusLines(
                                    localServer, true, Integer.MAX_VALUE)) {
                                Minecraft.getInstance().execute(() -> context.getSource()
                                        .sendSuccess(() -> Component.literal(line), false));
                            }
                        });
                        return Command.SINGLE_SUCCESS;
                    }
                    HyperConduitConfig config;
                    try {
                        config = ConfigHolder.getForConnection();
                    } catch (RuntimeException failure) {
                        context.getSource().sendFailure(Component.literal(ConfigErrorText.describe(failure)));
                        return 0;
                    }
                    for (String line : clientStatusLines(activeConnection(), config, true)) {
                        context.getSource().sendSuccess(() -> Component.literal(line), false);
                    }
                    return Command.SINGLE_SUCCESS;
                })));
    }

    @SubscribeEvent
    public static void announceTunnel(ClientPlayerNetworkEvent.LoggingIn event) {
        Connection connection = event.getConnection();
        if (!isTunnel(connection)) {
            return;
        }
        event.getPlayer().sendSystemMessage(Component.literal("[HyperConduit] 隧道已连接"));
    }

    static List<String> clientStatusLines(Connection connection, HyperConduitConfig config) {
        return clientStatusLines(connection, config, false);
    }

    static List<String> clientStatusLines(Connection connection, HyperConduitConfig config,
                                          boolean includeSamples) {
        if (!isTunnel(connection)) {
            String state = config == null || config.enabled ? "§e[未使用隧道]§r" : "§7[已禁用]§r";
            return List.of("§b[HyperConduit]§r " + state);
        }
        var metrics = TunnelMetrics.connection(connection.channel());
        List<String> lines = new ArrayList<>();
        lines.add("§b[HyperConduit]§r §a隧道已连接§r");
        lines.add("§f传输：§r" + TelemetryText.transport(metrics, true));
        lines.add("§f延迟：§r" + TelemetryText.latency(metrics));
        lines.add("§f隧道压缩：§r" + TelemetryText.compressionLabel(metrics));
        String ratio = TelemetryText.compressionRatio(metrics, true);
        if (ratio != null) {
            lines.add("§f压缩率：§r" + ratio);
        }
        String codec = TelemetryText.codecP95(metrics, includeSamples);
        if (codec != null) {
            lines.add("§f编解码 P95：§r" + codec);
        }
        return lines;
    }

    private static boolean isTunnel(Connection connection) {
        return connection != null && connection.channel() != null && connection.channel().isActive()
                && Boolean.TRUE.equals(connection.channel().attr(TunnelAttributes.TUNNEL).get());
    }

    private static Connection activeConnection() {
        Minecraft minecraft = Minecraft.getInstance();
        if (minecraft.getConnection() == null) {
            return null;
        }
        return minecraft.getConnection().getConnection();
    }
}
