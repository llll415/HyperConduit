package io.hyperconduit.neoforge.client;

import io.hyperconduit.mod.bridge.CompressionText;
import io.hyperconduit.mod.config.ConfigHolder;
import io.hyperconduit.mod.config.HyperConduitConfig;
import io.hyperconduit.sidecar.CompressionDetails;
import net.minecraft.client.gui.GuiGraphics;
import net.minecraft.client.gui.components.Button;
import net.minecraft.client.gui.components.EditBox;
import net.minecraft.client.gui.components.Tooltip;
import net.minecraft.client.gui.screens.Screen;
import net.minecraft.network.chat.CommonComponents;
import net.minecraft.network.chat.Component;
import net.minecraft.network.chat.Style;
import net.minecraft.util.FormattedCharSequence;

import java.util.function.Consumer;
import java.util.ArrayList;
import java.util.List;

/**
 * Compact two-column editor for the HY2 configuration.
 *
 * <p>The screen opens by reading the file from disk and keeps two independent copies: {@code base}
 * is the snapshot used for conflict detection, {@code config} is the edited copy. Saving re-reads
 * the file and refuses to overwrite it when another process changed it in the meantime.
 *
 * <p>Token fields are intentionally blank on open: an existing token is never rendered in plaintext.
 * Typing a new value replaces it, while leaving the field empty keeps the stored token.
 */
public final class HyperConduitConfigScreen extends Screen {

    private static final int TITLE_COLOR = 0xFFFFFF;
    private static final int LABEL_COLOR = 0xE0E0E0;
    private static final int HINT_COLOR = 0xE8E8E8;
    private static final int ERROR_COLOR = 0xFF8080;
    private static final String ERROR_PREFIX = "[HyperConduit] ";
    private static final int ROW = 20;
    private static final int TOP = 32;

    private final Screen parent;
    private final HyperConduitConfig base;
    private final HyperConduitConfig config;
    private final String loadError;

    private int leftX;
    private int rightX;
    private int labelWidth;

    private EditBox upMbps;
    private EditBox downMbps;
    private EditBox clientToken;
    private EditBox serverToken;
    private EditBox connectTimeout;
    private EditBox maxConnections;
    private EditBox proxySources;
    private Button compressionAlgorithm;
    private Button compressionPreset;
    private EditBox compressionMinBytes;
    private String errorMessage;

    public HyperConduitConfigScreen(Screen parent) {
        super(Component.literal("HyperConduit"));
        this.parent = parent;
        HyperConduitConfig loaded = null;
        String readError = null;
        try {
            loaded = ConfigHolder.get();
            if (loaded == null) {
                readError = ERROR_PREFIX + "配置目录尚未初始化，无法读取配置。";
            }
        } catch (RuntimeException e) {
            // Never fall back to defaults silently: that would let a later save overwrite a file
            // the user (or another tool) is still fixing.
            readError = friendlyReadError(e.getMessage());
        }
        this.base = loaded == null ? new HyperConduitConfig() : loaded.copy();
        this.config = base.copy();
        this.loadError = readError;
    }

    @Override
    protected void init() {
        int columnWidth = Math.min(190, Math.max(120, (width - 24) / 2));
        labelWidth = Math.min(84, columnWidth / 2);
        int fieldWidth = columnWidth - labelWidth;
        leftX = width / 2 - columnWidth - 4;
        rightX = width / 2 + 4;

        int leftY = TOP;
        addRenderableWidget(toggleButton(leftX, leftY, columnWidth, "启用 HyperConduit", config.enabled,
                value -> config.enabled = value));
        leftY += ROW;

        upMbps = numericBox(leftX + labelWidth, leftY, fieldWidth, config.upMbps, "发送 Mbps");
        upMbps.setTooltip(Tooltip.create(Component.literal("客户端：上传带宽；服务端：单连接 Brutal 发送上限。0 不声明带宽")));
        addRenderableWidget(upMbps);
        leftY += ROW;

        downMbps = numericBox(leftX + labelWidth, leftY, fieldWidth, config.downMbps, "接收 Mbps");
        downMbps.setTooltip(Tooltip.create(Component.literal("客户端：下载带宽；服务端：单连接 Brutal 接收上限。0 不声明带宽")));
        addRenderableWidget(downMbps);
        leftY += ROW;

        Button congestion = Button.builder(congestionLabel(config.congestion), button -> {
            config.congestion = isBbr(config.congestion) ? "reno" : "bbr";
            button.setMessage(congestionLabel(config.congestion));
        }).bounds(leftX, leftY, columnWidth, 20).build();
        congestion.setTooltip(Tooltip.create(Component.literal("BBR 适合高带宽；Reno 更保守")));
        addRenderableWidget(congestion);
        leftY += ROW;

        Button disableBrutal = toggleButton(leftX, leftY, columnWidth, "禁用 Brutal", config.disableBrutal,
                value -> config.disableBrutal = value);
        disableBrutal.setTooltip(Tooltip.create(Component.literal("仅主机生效：双向改用本地 BBR/Reno，不拒绝连接")));
        addRenderableWidget(disableBrutal);
        leftY += ROW;

        Button disableTcp = toggleButton(leftX, leftY, columnWidth, "禁止原版 TCP", config.disableVanillaTcp,
                value -> config.disableVanillaTcp = value);
        disableTcp.setTooltip(Tooltip.create(Component.literal("仅主机生效：只接受 HyperConduit 隧道连接")));
        addRenderableWidget(disableTcp);
        leftY += ROW;

        Button proxyProtocol = toggleButton(leftX, leftY, columnWidth, "Proxy Protocol v2", config.proxyProtocolV2,
                value -> config.proxyProtocolV2 = value);
        proxyProtocol.setTooltip(Tooltip.create(Component.literal("仅主机：接收可信中转传来的玩家 IP")));
        addRenderableWidget(proxyProtocol);
        leftY += ROW;
        proxySources = new EditBox(font, leftX + labelWidth, leftY, fieldWidth, 20,
                Component.literal("可信来源"));
        proxySources.setMaxLength(4096);
        proxySources.setValue(String.join(", ", config.proxyProtocolTrustedSources));
        proxySources.setHint(Component.literal("IP 或 CIDR，逗号分隔"));
        proxySources.setTooltip(Tooltip.create(Component.literal("可信转发端的 IP/CIDR，用英文逗号分隔")));
        addRenderableWidget(proxySources);

        int rightY = TOP;
        clientToken = tokenBox(rightX + labelWidth, rightY, fieldWidth, config.clientToken, "客户端口令");
        addRenderableWidget(clientToken);
        rightY += ROW;

        serverToken = tokenBox(rightX + labelWidth, rightY, fieldWidth, config.serverToken, "服务器口令");
        addRenderableWidget(serverToken);
        rightY += ROW;

        connectTimeout = numericBox(rightX + labelWidth, rightY, fieldWidth, config.connectTimeoutMs, "连接超时");
        addRenderableWidget(connectTimeout);
        rightY += ROW;

        maxConnections = numericBox(rightX + labelWidth, rightY, fieldWidth, config.maxConnections, "最大连接数");
        addRenderableWidget(maxConnections);
        rightY += ROW;
        int compressionWidth = Math.max(60, (columnWidth - 4) / 2);
        compressionAlgorithm = Button.builder(
                        Component.literal("压缩: " + CompressionText.algorithmLabel(config.compressionAlgorithm)),
                        button -> {
                            config.compressionAlgorithm = nextAlgorithm(config.compressionAlgorithm);
                            if (!CompressionDetails.NONE.equals(config.compressionAlgorithm)) {
                                // An unavailable preset (for example best under LZ4) must never
                                // make the surrounding save fail after switching algorithms.
                                config.compressionPreset = CompressionDetails.presetFor(
                                        config.compressionAlgorithm, config.compressionPreset);
                            }
                            refreshCompressionButtons();
                        })
                .bounds(rightX, rightY, compressionWidth, 20).build();
        addRenderableWidget(compressionAlgorithm);
        compressionPreset = Button.builder(
                        Component.literal("预设: " + CompressionText.presetLabel(
                                config.compressionAlgorithm, config.compressionPreset)),
                        button -> {
                            config.compressionPreset = nextPreset(
                                    config.compressionAlgorithm, config.compressionPreset);
                            refreshCompressionButtons();
                        })
                .bounds(rightX + columnWidth - compressionWidth, rightY, compressionWidth, 20).build();
        addRenderableWidget(compressionPreset);
        rightY += ROW;
        compressionMinBytes = numericBox(rightX + labelWidth, rightY, fieldWidth,
                config.compressionMinBytes, "最小压缩块大小（字节）");
        compressionMinBytes.setTooltip(Tooltip.create(Component.literal(
                "仅主机生效：小于此大小的隧道数据块直接发送，不尝试压缩（各压缩算法共用）。"
                        + "设为 0 则不按大小跳过。重启隧道后生效。")));
        addRenderableWidget(compressionMinBytes);
        refreshCompressionButtons();
        rightY += ROW + 4;
        addRenderableWidget(Button.builder(Component.literal("清除客户端口令"), button -> {
            config.clientToken = ""; clientToken.setValue(""); clientToken.setHint(Component.literal("留空不使用"));
        }).bounds(rightX,rightY,columnWidth,20).build());
        rightY += ROW;
        addRenderableWidget(Button.builder(Component.literal("清除服务器口令"), button -> {
            config.serverToken = ""; serverToken.setValue(""); serverToken.setHint(Component.literal("留空不使用"));
        }).bounds(rightX,rightY,columnWidth,20).build());
        rightY += ROW;
        addRenderableWidget(Button.builder(Component.literal("已信任服务器…"), button ->
                        minecraft.setScreen(new KnownServersScreen(this)))
                .bounds(rightX, rightY, columnWidth, 20).build());
        int bottom = height - 24;
        int buttonWidth = Math.min(98, (width - 30) / 2);
        Button save = Button.builder(Component.literal("保存"), button -> saveAndClose())
                .bounds(width / 2 - buttonWidth - 2, bottom, buttonWidth, 20).build();
        save.active = loadError == null;
        addRenderableWidget(save);
        addRenderableWidget(Button.builder(CommonComponents.GUI_CANCEL, button -> onClose())
                .bounds(width / 2 + 2, bottom, buttonWidth, 20).build());
    }

    @Override
    public void render(GuiGraphics graphics, int mouseX, int mouseY, float partialTick) {
        super.render(graphics, mouseX, mouseY, partialTick);

        drawCentered(graphics, title, 10, TITLE_COLOR);
        String notice = errorMessage != null ? errorMessage : loadError;
        if (notice != null) {
            drawCenteredWrapped(graphics, notice, 24, ERROR_COLOR);
        } else {
            drawCenteredWrapped(graphics,
                    "保存后将在下一次连接或开放局域网时生效；主机配置需重启隧道程序应用",
                    24, HINT_COLOR);
        }

        drawFieldLabel(graphics, "发送Mbps", upMbps);
        drawFieldLabel(graphics, "接收Mbps", downMbps);
        drawFieldLabel(graphics, "客户端口令", clientToken);
        drawFieldLabel(graphics, "服务器口令", serverToken);
        drawFieldLabel(graphics, "超时(ms)", connectTimeout);
        drawFieldLabel(graphics, "最大连接", maxConnections);
        drawFieldLabel(graphics, "可信来源", proxySources);
        if (compressionMinBytes != null && compressionMinBytes.visible) {
            drawScaledFieldLabel(graphics, "最小压缩块大小（字节）", compressionMinBytes);
        }
    }

    private void drawCentered(GuiGraphics graphics, Component text, int y, int color) {
        graphics.drawString(font, text, (width - font.width(text)) / 2, y, color, true);
    }

    private void drawCenteredWrapped(GuiGraphics graphics, String text, int y, int color) {
        for (FormattedCharSequence line : font.split(Component.literal(text), Math.max(80, width - 16))) {
            graphics.drawString(font, line, (width - font.width(line)) / 2, y, color, true);
            y += 9;
        }
    }

    private void drawFieldLabel(GuiGraphics graphics, String text, EditBox box) {
        if (box == null) {
            return;
        }
        graphics.drawString(font, text, box.getX() - labelWidth, box.getY() + 6, LABEL_COLOR, true);
    }

    /** Draws a label that may be wider than {@link #labelWidth} by shrinking it to fit. */
    private void drawScaledFieldLabel(GuiGraphics graphics, String text, EditBox box) {
        int textWidth = font.width(text);
        float scale = textWidth <= labelWidth ? 1.0f : (float) labelWidth / textWidth;
        float x = box.getX() - labelWidth;
        float y = box.getY() + (box.getHeight() - font.lineHeight * scale) / 2.0f;
        graphics.pose().pushPose();
        graphics.pose().scale(scale, scale, 1.0f);
        graphics.drawString(font, text, Math.round(x / scale), Math.round(y / scale),
                LABEL_COLOR, true);
        graphics.pose().popPose();
    }

    private void refreshCompressionButtons() {
        if (compressionAlgorithm != null) {
            compressionAlgorithm.setMessage(Component.literal(
                    "压缩: " + CompressionText.algorithmLabel(config.compressionAlgorithm)));
        }
        String algorithm = config.compressionAlgorithm;
        boolean compressed = !CompressionDetails.presetsFor(algorithm).isEmpty();
        boolean hasPresetChoice = CompressionDetails.presetsFor(algorithm).size() > 1;
        if (compressionAlgorithm != null) {
            boolean experimental = compressed && !CompressionDetails.ZSTD.equals(algorithm)
                    && !CompressionDetails.LZ4.equals(algorithm);
            compressionAlgorithm.setTooltip(Tooltip.create(Component.literal(
                    "仅主机生效：经过 HC 隧道的上行和下行均使用此算法。\n重启隧道后生效。"
                            + (experimental ? "\n当前算法为实验性。" : ""))));
        }
        if (compressionPreset != null) {
            compressionPreset.visible = compressed;
            compressionPreset.active = hasPresetChoice;
            compressionPreset.setMessage(Component.literal(
                    "预设: " + CompressionText.presetLabel(
                            config.compressionAlgorithm, config.compressionPreset)));
            compressionPreset.setTooltip(Tooltip.create(Component.literal(presetHint(algorithm))));
        }
        if (compressionMinBytes != null) {
            // The host threshold is shared by every compressed algorithm.
            compressionMinBytes.visible = compressed;
            compressionMinBytes.active = compressed;
        }
    }

    private static String presetHint(String algorithm) {
        String options = switch (algorithm == null ? CompressionDetails.NONE : algorithm) {
            case CompressionDetails.ZSTD -> "可选：快速（默认）、均衡、较高压缩、高压缩。";
            case CompressionDetails.LZ4 -> "可选：快速（默认）、HC1–HC9。";
            case CompressionDetails.S2 -> "可选：快速（默认）、较高压缩、最高压缩。";
            case CompressionDetails.LZMA2 -> "可选：快速（默认）、较高压缩。"
                    + "较高压缩处理重复数据时，单块编码可能耗时数秒。";
            case CompressionDetails.BROTLI -> "可选：q0–q11，默认 q5。";
            case CompressionDetails.KANZI -> "可选：L0–L9，默认 L3。L0 不压缩；L8–L9 的内存分配开销较高。";
            default -> "选择压缩算法后可调整预设。";
        };
        return "仅主机生效：上行和下行使用同一预设。重启隧道后生效。\n" + options;
    }

    private static String nextAlgorithm(String current) {
        List<String> algorithms = CompressionDetails.algorithms();
        int index = current == null ? -1 : algorithms.indexOf(current);
        return index < 0 ? CompressionDetails.ZSTD : algorithms.get((index + 1) % algorithms.size());
    }

    private static String nextPreset(String algorithm, String current) {
        List<String> presets = CompressionDetails.presetsFor(algorithm);
        if (presets.isEmpty()) {
            return CompressionDetails.FAST;
        }
        int index = presets.indexOf(current);
        return presets.get((index + 1) % presets.size());
    }

    private Button toggleButton(int x, int y, int width, String label, boolean initial,
                                Consumer<Boolean> setter) {
        boolean[] state = {initial};
        return Button.builder(toggleLabel(label, initial), button -> {
            state[0] = !state[0];
            button.setMessage(toggleLabel(label, state[0]));
            setter.accept(state[0]);
        }).bounds(x, y, width, 20).build();
    }

    private EditBox numericBox(int x, int y, int width, int value, String narration) {
        EditBox box = new EditBox(font, x, y, width, 20, Component.literal(narration));
        box.setFilter(text -> text.isEmpty() || text.matches("\\d{0,8}"));
        box.setValue(Integer.toString(value));
        return box;
    }

    private EditBox tokenBox(int x, int y, int width, String existing, String narration) {
        EditBox box = new EditBox(font, x, y, width, 20, Component.literal(narration));
        box.setMaxLength(1024);
        box.setFilter(text -> text.length() <= 1024
                && text.chars().allMatch(c -> c >= 0x20 && c <= 0x7E));
        box.setHint(Component.literal(existing.isEmpty() ? "留空不使用" : "已设置·留空保持"));
        box.setFormatter((text, cursor) -> maskToken(text));
        // Never put the stored token into the box: it must not be rendered in plaintext.
        return box;
    }

    private static FormattedCharSequence maskToken(String text) {
        if (text.isEmpty()) {
            return FormattedCharSequence.EMPTY;
        }
        return FormattedCharSequence.forward("•".repeat(text.length()), Style.EMPTY);
    }

    private void saveAndClose() {
        if (loadError != null) {
            errorMessage = loadError;
            return;
        }
        try {
            applyFields();
            ConfigHolder.compareAndSave(base, config);
            minecraft.setScreen(parent);
        } catch (RuntimeException e) {
            errorMessage = friendlyError(e.getMessage());
        }
    }

    private void applyFields() {
        config.upMbps = parse(upMbps, 0);
        config.downMbps = parse(downMbps, 0);
        config.connectTimeoutMs = parse(connectTimeout, 5000);
        config.maxConnections = parse(maxConnections, 64);
        config.compressionMinBytes = parse(compressionMinBytes,
                HyperConduitConfig.DEFAULT_COMPRESSION_MIN_BYTES);
        if (!CompressionDetails.NONE.equals(config.compressionAlgorithm)) {
            // Defensive: a preset left over from a previous algorithm must not block saving.
            config.compressionPreset = CompressionDetails.presetFor(
                    config.compressionAlgorithm, config.compressionPreset);
        }

        String client = clientToken.getValue();
        if (!client.isEmpty()) {
            config.clientToken = client;
        }
        String server = serverToken.getValue();
        if (!server.isEmpty()) {
            config.serverToken = server;
        }
        config.proxyProtocolTrustedSources = parseSources(proxySources.getValue());
    }

    private static List<String> parseSources(String text) {
        List<String> values = new ArrayList<>();
        for (String part : text.split(",", -1)) {
            String value = part.trim();
            if (!value.isEmpty()) values.add(value);
        }
        return values;
    }

    private static int parse(EditBox box, int fallback) {
        String value = box.getValue().trim();
        if (value.isEmpty()) {
            return fallback;
        }
        try {
            return Integer.parseInt(value);
        } catch (NumberFormatException e) {
            return fallback;
        }
    }

    private static String friendlyReadError(String code) {
        String message = switch (code == null ? "" : code) {
            case "config_too_large" -> "配置文件过大。";
            case "config_permissions" -> "配置文件权限异常。";
            default -> "配置文件格式或编码无效。";
        };
        return ERROR_PREFIX + message + "已阻止保存以免覆盖。";
    }

    private static String friendlyError(String code) {
        if (code == null) {
            return ERROR_PREFIX + "保存失败，请检查配置。";
        }
        String message = switch (code) {
            case "config_up_mbps", "config_down_mbps" -> "带宽必须在 0–1000000 Mbps 之间。";
            case "config_congestion" -> "拥塞控制只能是 BBR 或 Reno。";
            case "config_compression_algorithm" ->
                    "隧道压缩算法只能是 none、zstd、lz4、s2、lzma2、brotli 或 kanzi。";
            case "config_compression_preset" ->
                    "隧道压缩预设无效：Zstd 支持 fast/balanced/better/best，"
                            + "LZ4 支持 fast/hc1–hc9，S2 支持 fast/better/best，"
                            + "LZMA2 支持 fast/better，Brotli 支持 q0–q11，"
                            + "Kanzi 支持 l0–l9（默认 l3）。";
            case "config_compression_min_bytes" ->
                    "最小压缩块大小无效，请输入 0 至 65536 之间的整数。";
            case "config_client_token", "config_server_token" ->
                    "口令只能包含可打印 ASCII 字符（≤1024，首尾不能为空白）。";
            case "config_connect_timeout" -> "连接超时必须在 100–120000 毫秒之间。";
            case "config_max_connections" -> "最大连接数必须在 1–4096 之间。";
            case "config_proxy_protocol_source" ->
                    "可信来源必须是 IP 或 CIDR 字面值（不支持域名），用逗号分隔。";
            case "config_proxy_protocol_sources_required" ->
                    "启用 Proxy Protocol v2 时至少需要一个可信来源。";
            case "config_proxy_protocol_sources_limit" ->
                    "可信来源最多 128 条。";
            case "config_conflict" ->
                    "配置文件已被外部修改，本次保存已取消。请关闭后重新打开设置以载入最新内容。";
            case "config_read", "config_invalid", "config_duplicate_field", "config_unknown_field" ->
                    "无法读取配置文件，已阻止保存以免覆盖。";
            case "HyperConduit config directory is not installed" -> "配置目录尚未初始化，无法保存。";
            case "config_write", "config_directory", "config_permissions" -> "无法安全写入配置文件。";
            case "config_too_large" -> "配置文件过大。";
            default -> "保存失败，请检查配置。";
        };
        return ERROR_PREFIX + message;
    }

    private static Component toggleLabel(String label, boolean value) {
        return Component.literal(label + ": " + (value ? "开启" : "关闭"));
    }

    private static Component congestionLabel(String congestion) {
        return Component.literal("拥塞控制: " + (isBbr(congestion) ? "BBR" : "Reno"));
    }

    private static boolean isBbr(String congestion) {
        return congestion != null && congestion.equalsIgnoreCase("bbr");
    }

    @Override
    public void onClose() {
        minecraft.setScreen(parent);
    }
}
