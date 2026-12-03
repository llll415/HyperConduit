package io.hyperconduit.velocity.agent;

import io.netty.channel.Channel;
import io.netty.handler.codec.haproxy.HAProxyMessage;
import io.netty.handler.codec.haproxy.HAProxyProtocolVersion;
import io.netty.util.AttributeKey;
import org.objectweb.asm.ClassReader;
import org.objectweb.asm.ClassWriter;
import org.objectweb.asm.Opcodes;
import org.objectweb.asm.tree.*;

import javax.crypto.Mac;
import javax.crypto.spec.SecretKeySpec;
import java.lang.instrument.ClassFileTransformer;
import java.lang.instrument.Instrumentation;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.ProtectionDomain;
import java.security.SecureRandom;
import java.util.HexFormat;
import java.util.concurrent.atomic.AtomicBoolean;

public final class CompressionAgent {
    private static final String PROPERTY = "io.hyperconduit.velocity.agent.compressionKey";
    private static final String CONNECTION = "com/velocitypowered/proxy/connection/MinecraftConnection";
    private static final String LOGIN = "com/velocitypowered/proxy/connection/client/AuthSessionHandler";
    private static final String LENGTH_ENCODER = "com/velocitypowered/proxy/protocol/netty/MinecraftVarintLengthEncoder";
    private static final int MAX_FRAME_LENGTH = 8 * 1024 * 1024;
    private static final String CHANNEL = "Lio/netty/channel/Channel;";
    private static final String HOOKS = "io/hyperconduit/velocity/agent/CompressionAgent";
    private static final AttributeKey<Boolean> BYPASS = AttributeKey.valueOf(HOOKS + ".bypass");
    private static final byte[] KEY = new byte[32];
    private static final AtomicBoolean BYPASS_LOGGED = new AtomicBoolean();
    private static final AtomicBoolean REJECTION_LOGGED = new AtomicBoolean();
    private static final AtomicBoolean OVERSIZE_LOGGED = new AtomicBoolean();
    private static volatile boolean ready;

    private CompressionAgent() {}

    public static void premain(String arguments, Instrumentation instrumentation) {
        System.clearProperty(PROPERTY);
        new SecureRandom().nextBytes(KEY);
        class HooksTransformer implements ClassFileTransformer {
            private boolean connectionHook;
            private boolean loginHook;

            @Override
            public synchronized byte[] transform(ClassLoader loader, String name, Class<?> type,
                                                 ProtectionDomain domain, byte[] bytes) {
                if (!CONNECTION.equals(name) && !LOGIN.equals(name) && !LENGTH_ENCODER.equals(name)) return null;
                try {
                    if (loader != CompressionAgent.class.getClassLoader()) {
                        throw new IllegalStateException("unsupported class loader");
                    }
                    byte[] patched = patch(name, bytes);
                    if (CONNECTION.equals(name)) connectionHook = true;
                    if (LOGIN.equals(name)) loginHook = true;
                    return patched;
                } catch (RuntimeException | LinkageError failure) {
                    System.err.println("[HyperConduit] Velocity Java agent 注入点不兼容：" + name);
                    return null;
                }
            }
        }
        HooksTransformer transformer = new HooksTransformer();
        instrumentation.addTransformer(transformer);
        // Resolve both targets without initialization before the plugin starts the tunnel.
        for (String target : new String[]{CONNECTION, LOGIN}) {
            try {
                Class.forName(target.replace('/', '.'), false, CompressionAgent.class.getClassLoader());
            } catch (ClassNotFoundException | LinkageError failure) {
                ready = false;
                System.clearProperty(PROPERTY);
                System.err.println("[HyperConduit] 无法加载 Velocity Java agent 的注入目标（"
                        + failure.getClass().getSimpleName() + "），保留原版 Zlib 设置。");
                return;
            }
        }
        if (!transformer.connectionHook || !transformer.loginHook) {
            System.err.println("[HyperConduit] Velocity Java agent 注入不完整，保留原版 Zlib 设置。");
            return;
        }
        System.setProperty(PROPERTY, HexFormat.of().formatHex(KEY));
        ready = true;
        System.out.println("[HyperConduit] Velocity Java agent 注入成功。");
        try {
            Class.forName(LENGTH_ENCODER.replace('/', '.'), false, CompressionAgent.class.getClassLoader());
        } catch (ClassNotFoundException | LinkageError failure) {
            System.err.println("[HyperConduit] Velocity 无压缩帧长度诊断不可用。");
        }
    }

    static byte[] patch(String name, byte[] bytes) {
        ClassNode node = new ClassNode();
        new ClassReader(bytes).accept(node, 0);
        int hooks = 0;
        if (CONNECTION.equals(name)) {
            for (MethodNode method : node.methods) {
                if (!method.name.equals("channelRead") || !method.desc.equals(
                        "(Lio/netty/channel/ChannelHandlerContext;Ljava/lang/Object;)V")) continue;
                for (AbstractInsnNode instruction : method.instructions.toArray()) {
                    if (!(instruction instanceof TypeInsnNode cast) || cast.getOpcode() != Opcodes.CHECKCAST
                            || !cast.desc.equals("io/netty/handler/codec/haproxy/HAProxyMessage")) continue;
                    InsnList hook = new InsnList();
                    hook.add(new InsnNode(Opcodes.DUP));
                    hook.add(new VarInsnNode(Opcodes.ALOAD, 1));
                    hook.add(new MethodInsnNode(Opcodes.INVOKEINTERFACE,
                            "io/netty/channel/ChannelHandlerContext", "channel", "()" + CHANNEL, true));
                    hook.add(new MethodInsnNode(Opcodes.INVOKESTATIC, HOOKS, "observe",
                            "(Lio/netty/handler/codec/haproxy/HAProxyMessage;" + CHANNEL + ")V", false));
                    method.instructions.insert(instruction, hook);
                    hooks++;
                }
            }
        } else if (LENGTH_ENCODER.equals(name)) {
            for (MethodNode method : node.methods) {
                if (!method.name.equals("encode") || !method.desc.equals(
                        "(Lio/netty/channel/ChannelHandlerContext;Lio/netty/buffer/ByteBuf;Ljava/util/List;)V")) continue;
                for (AbstractInsnNode instruction : method.instructions.toArray()) {
                    if (!(instruction instanceof MethodInsnNode call) || !call.owner.equals("io/netty/buffer/ByteBuf")
                            || !call.name.equals("readableBytes") || !call.desc.equals("()I")) continue;
                    InsnList hook = new InsnList();
                    hook.add(new InsnNode(Opcodes.DUP));
                    hook.add(new VarInsnNode(Opcodes.ALOAD, 1));
                    hook.add(new MethodInsnNode(Opcodes.INVOKEINTERFACE,
                            "io/netty/channel/ChannelHandlerContext", "channel", "()" + CHANNEL, true));
                    hook.add(new MethodInsnNode(Opcodes.INVOKESTATIC, HOOKS, "checkFrameLength",
                            "(I" + CHANNEL + ")V", false));
                    method.instructions.insert(instruction, hook);
                    hooks++;
                }
            }
        } else {
            for (MethodNode method : node.methods) {
                if (!method.name.equals("startLoginCompletion") || !method.desc.equals(
                        "(Lcom/velocitypowered/proxy/connection/client/ConnectedPlayer;)V")) continue;
                for (AbstractInsnNode instruction : method.instructions.toArray()) {
                    if (!(instruction instanceof MethodInsnNode call) || !call.owner.equals(
                            "com/velocitypowered/proxy/config/VelocityConfiguration")
                            || !call.name.equals("getCompressionThreshold") || !call.desc.equals("()I")) continue;
                    InsnList hook = new InsnList();
                    hook.add(new VarInsnNode(Opcodes.ALOAD, 0));
                    hook.add(new FieldInsnNode(Opcodes.GETFIELD, LOGIN, "mcConnection", "L" + CONNECTION + ";"));
                    hook.add(new MethodInsnNode(Opcodes.INVOKEVIRTUAL, CONNECTION, "getChannel", "()" + CHANNEL, false));
                    hook.add(new MethodInsnNode(Opcodes.INVOKESTATIC, HOOKS, "threshold", "(I" + CHANNEL + ")I", false));
                    method.instructions.insert(instruction, hook);
                    hooks++;
                }
            }
        }
        if (hooks != 1) throw new IllegalStateException("expected one hook");
        ClassWriter writer = new ClassWriter(ClassWriter.COMPUTE_MAXS);
        node.accept(writer);
        return writer.toByteArray();
    }

    public static void observe(HAProxyMessage message, Channel channel) {
        if (!ready || message.protocolVersion() != HAProxyProtocolVersion.V2
                || !(channel.remoteAddress() instanceof InetSocketAddress peer)
                || !(channel.localAddress() instanceof InetSocketAddress local)
                || peer.getAddress() == null || !peer.getAddress().isLoopbackAddress()
                || local.getAddress() == null || !local.getAddress().isLoopbackAddress()) return;
        byte[] marker = null;
        for (var tlv : message.tlvs()) {
            if (Byte.toUnsignedInt(tlv.typeByteValue()) != 0xe0) continue;
            var content = tlv.content();
            if (marker != null || content.readableBytes() != 33 || content.getByte(content.readerIndex()) != 1) {
                logRejectedMarker();
                return;
            }
            marker = new byte[32];
            content.getBytes(content.readerIndex() + 1, marker);
        }
        if (marker == null) return;
        try {
            Mac mac = Mac.getInstance("HmacSHA256");
            mac.init(new SecretKeySpec(KEY, "HmacSHA256"));
            String input = "HyperConduit velocity compression v1\n" + peer.getPort() + "\n" + local.getPort();
            if (MessageDigest.isEqual(marker, mac.doFinal(input.getBytes(StandardCharsets.US_ASCII)))) {
                channel.attr(BYPASS).set(true);
            } else {
                logRejectedMarker();
            }
        } catch (java.security.GeneralSecurityException ignored) {
            logRejectedMarker();
        }
    }

    private static void logRejectedMarker() {
        if (REJECTION_LOGGED.compareAndSet(false, true)) {
            System.err.println("[HyperConduit] Velocity 压缩桥接标记验证失败，该连接保留原版 Zlib 设置。");
        }
    }

    public static int threshold(int configured, Channel channel) {
        if (!ready || !Boolean.TRUE.equals(channel.attr(BYPASS).get())) return configured;
        if (configured >= 0 && BYPASS_LOGGED.compareAndSet(false, true)) {
            System.out.println("[HyperConduit] 已为一条协商到隧道压缩的连接跳过 Velocity 原版 Zlib。");
        }
        return -1;
    }

    public static void checkFrameLength(int length, Channel channel) {
        if (length > MAX_FRAME_LENGTH && ready && Boolean.TRUE.equals(channel.attr(BYPASS).get())
                && OVERSIZE_LOGGED.compareAndSet(false, true)) {
            System.err.println("[HyperConduit] Velocity 无压缩出站帧超出长度限制："
                    + length + " 字节，上限 " + MAX_FRAME_LENGTH + " 字节。");
        }
    }
}
