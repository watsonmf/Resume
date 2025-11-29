# DockerHost
DockerHost is a lightweight binary meant to live on the high-performance VMs created by the High-Performance VM script in this
repository. This uses host networking and a local registry to create data-generation minions for performance testing. Each
container will have line-rate access to the host's SR-IOV interfaces.
