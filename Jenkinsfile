pipeline {
    agent any
    options { disableConcurrentBuilds() }
    parameters {
        choice(name: 'ENV', choices: ['dev', 'beta', 'prod'], description: '打包环境，镜像内含对应的 pf.<环境>.yaml')
        booleanParam(name: 'PUSH_IMAGE', defaultValue: false, description: '确认 Docker Hub 仓库为私有后推送含密钥的镜像')
        string(name: 'BRANCH', defaultValue: 'v1008', trim: true, description: '要构建的 Git 分支名称')
    }
    environment { IMAGE = 'xiaoguyun/gogs-all' }
    stages {
        stage('检出代码') {
            steps {
                deleteDir()
                git branch: params.BRANCH, url: 'https://github.com/gogu-x/gogs.git'
                script {
                    if (!(params.ENV in ['dev', 'beta', 'prod'])) {
                        error('不支持的打包环境')
                    }
                    env.PF_ENV = params.ENV
                    env.PREFIX = params.BRANCH.replaceAll('[^A-Za-z0-9_.-]', '-').replaceAll('^[.-]+', 'b-').take(90) + '-' + params.ENV
                    env.VERSION = env.PREFIX + '-' + sh(script: 'git rev-parse --short=12 HEAD', returnStdout: true).trim()
                }
            }
        }
        stage('构建并归档单镜像') {
            steps {
                sh '''
                    set -eu
                    PF_YAML="conf/pf.$PF_ENV.yaml"
                    if [ ! -s "$PF_YAML" ]; then
                        echo "缺少环境配置或文件为空 $PF_YAML" >&2
                        exit 1
                    fi
                    docker build -f all.Dockerfile -t "$IMAGE:$VERSION" --build-arg PF_ENV="$PF_ENV" .
                    set +x
                    checksum=$(sha256sum < "$PF_YAML" | cut -d' ' -f1)
                    actual=$(docker run --rm --network none --entrypoint sha256sum "$IMAGE:$VERSION" "$PF_YAML")
                    test "${actual%% *}" = "$checksum"
                    set -x
                    for svc in battle game gate gmt; do
                        docker run --rm --network none "$IMAGE:$VERSION" --service-type "$svc" --help >/dev/null
                    done
                    docker run --rm --network none --entrypoint sh "$IMAGE:$VERSION" -ec '
                        test "$PWD" = /app
                        test "$GOTREE_ENV" = "$1"
                        test "$(ls -A conf)" = "pf.$1.yaml"
                        test ! -e /usr/local/bin/platform
                    ' check "$PF_ENV"
                    docker save -o "gogs-$VERSION.tar" "$IMAGE:$VERSION"
                    gzip "gogs-$VERSION.tar"
                '''
                archiveArtifacts artifacts: 'gogs-*.tar.gz', fingerprint: true
            }
        }
        stage('推送到 Docker Hub') {
            when { expression { params.PUSH_IMAGE } }
            steps {
                withCredentials([usernamePassword(credentialsId: 'dockerhub-xiaoguyun', usernameVariable: 'DH_USER', passwordVariable: 'DH_PASS')]) {
                    sh '''
                        set -eu
                        export DOCKER_CONFIG="$(mktemp -d)"
                        trap 'rm -rf "$DOCKER_CONFIG"' EXIT
                        printf '%s' "$DH_PASS" | docker login -u "$DH_USER" --password-stdin
                        docker push "$IMAGE:$VERSION"
                        docker tag "$IMAGE:$VERSION" "$IMAGE:$PREFIX-latest"
                        docker push "$IMAGE:$PREFIX-latest"
                    '''
                }
            }
        }
    }
    post {
        always {
            sh 'if [ -n "$VERSION" ]; then docker rmi "$IMAGE:$VERSION" "$IMAGE:$PREFIX-latest" || true; fi'
            deleteDir()
        }
    }
}
