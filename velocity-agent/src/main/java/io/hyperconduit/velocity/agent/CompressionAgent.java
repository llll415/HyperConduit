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

public final class CompressionAgent {
    private static final String PROPERTY = "io.hyperconduit.velocity.agent.compressionKey";
    private static final String CONNECTION = "com/velocitypowered/proxy/connection/MinecraftConnection";
    private static final String LOGIN = "com/velocitypowered/proxy/connection/client/AuthSessionHandler";
    private static final String CHANNEL = "Lio/netty/channel/Channel;";
    private static final String HOOKS = "io/hyperconduit/velocity/agent/CompressionAgent";
    private static final AttributeKey<Boolean> BYPASS = AttributeKey.valueOf(HOOKS + ".bypass");
    private static final byte[] KEY = new byte[32];
    private static volatile boolean ready;

    private CompressionAgent() {}

    public static void premain(String arguments, Instrumentation instrumentation) {
        System.clearProperty(PROPERTY);
        new SecureRandom().nextBytes(KEY);
        instrumentation.addTransformer(new ClassFileTransformer() {
            private boolean connectionHook;
            private boolean loginHook;

            @Override
            public synchronized byte[] transform(ClassLoader loader, String name, Class<?> type,
                                                 ProtectionDomain domain, byte[] bytes) {
                if (!CONNECTION.equals(name) && !LOGIN.equals(name)) return null;
                try {
                    if (loader != CompressionAgent.class.getClassLoader()) {
                        throw new IllegalStateException("unsupported class loader");
                    }
                    byte[] patched = patch(name, bytes);
                    if (CONNECTION.equals(name)) connectionHook = true;
                    else loginHook = true;
                    if (connectionHook && loginHook) {
                        System.setProperty(PROPERTY, HexFormat.of().formatHex(KEY));
                        ready = true;
                    }
                    return patched;
                } catch (RuntimeException | LinkageError failure) {
                    System.err.println("[HyperConduit] Velocity 压缩注入点不兼容：" + name);
                    return null;
                }
            }
        });
        // Resolve both targets without initialization before the plugin starts the tunnel.
        for (String target : new String[]{CONNECTION, LOGIN}) {
            try {
                Class.forName(target.replace('/', '.'), false, CompressionAgent.class.getClassLoader());
            } catch (ClassNotFoundException | LinkageError failure) {
                ready = false;
                System.clearProperty(PROPERTY);
                System.err.println("[HyperConduit] Velocity 压缩注入未启用。");
                return;
            }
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
            if (marker != null || content.readableBytes() != 33 || content.getByte(content.readerIndex()) != 1) return;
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
            }
        } catch (java.security.GeneralSecurityException ignored) {
            // Preserve Velocity's configured threshold if authentication is unavailable.
        }
    }

    public static int threshold(int configured, Channel channel) {
        return ready && Boolean.TRUE.equals(channel.attr(BYPASS).get()) ? -1 : configured;
    }
}
