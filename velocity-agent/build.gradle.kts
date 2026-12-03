val agentAsm by configurations.creating

dependencies {
    compileOnly("org.ow2.asm:asm-tree:9.7.1")
    agentAsm("org.ow2.asm:asm-tree:9.7.1") { isTransitive = false }
    compileOnly("io.netty:netty-codec-haproxy:4.1.97.Final")
    testImplementation("org.ow2.asm:asm-tree:9.7.1")
    testImplementation("io.netty:netty-codec-haproxy:4.1.97.Final")
}

tasks.jar {
    archiveBaseName.set("hyperconduit-velocity-agent")
    manifest.attributes["Premain-Class"] = "io.hyperconduit.velocity.agent.CompressionAgent"
    from({ agentAsm.map { zipTree(it) } }) {
        exclude("module-info.class", "META-INF/MANIFEST.MF")
    }
}
