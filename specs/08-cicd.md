# Spec 08 — CI/CD (GitHub Actions)

## What to build

Three GitHub Actions workflows in `.github/workflows/` with path filters so each only triggers on relevant changes.

---

## Required GitHub Secrets

```
AWS_ACCESS_KEY_ID        — IAM user with ECS/ECR/S3/CloudFront permissions
AWS_SECRET_ACCESS_KEY    — IAM user secret
AWS_REGION               — e.g. us-east-1
ECR_REGISTRY             — e.g. 123456789.dkr.ecr.us-east-1.amazonaws.com
ETH_RPC_URL              — used in integration test (optional)
DUNE_API_KEY             — used in integration test (optional)
```

---

## File: `.github/workflows/backend.yml`

```yaml
name: Backend CI/CD

on:
  push:
    paths:
      - 'backend/**'
  pull_request:
    paths:
      - 'backend/**'

env:
  GO_VERSION: '1.22'

jobs:
  test:
    name: Test (Go ${{ matrix.go }})
    runs-on: ubuntu-latest
    strategy:
      matrix:
        go: ['1.22', '1.23']

    services:
      postgres:
        image: postgres:16-alpine
        env:
          POSTGRES_USER: postgres
          POSTGRES_PASSWORD: postgres
          POSTGRES_DB: defi_analytics_test
        ports:
          - 5432:5432
        options: >-
          --health-cmd pg_isready
          --health-interval 10s
          --health-timeout 5s
          --health-retries 5

    steps:
      - uses: actions/checkout@v4

      - uses: actions/setup-go@v5
        with:
          go-version: ${{ matrix.go }}
          cache-dependency-path: backend/go.sum

      - name: Run go vet
        working-directory: backend
        run: go vet ./...

      - name: Run tests
        working-directory: backend
        env:
          DATABASE_URL: postgres://postgres:postgres@localhost:5432/defi_analytics_test?sslmode=disable
          ETH_RPC_URL: wss://placeholder.example.com  # unit tests don't need real RPC
          INDEXER_WORKERS: '2'
        run: go test -race -coverprofile=coverage.out ./...

      - name: Check coverage
        working-directory: backend
        run: go tool cover -func=coverage.out

  build-push:
    name: Build & Push to ECR
    runs-on: ubuntu-latest
    needs: test
    if: github.ref == 'refs/heads/main' && github.event_name == 'push'

    steps:
      - uses: actions/checkout@v4

      - name: Configure AWS credentials
        uses: aws-actions/configure-aws-credentials@v4
        with:
          aws-access-key-id:     ${{ secrets.AWS_ACCESS_KEY_ID }}
          aws-secret-access-key: ${{ secrets.AWS_SECRET_ACCESS_KEY }}
          aws-region:            ${{ secrets.AWS_REGION }}

      - name: Login to ECR
        uses: aws-actions/amazon-ecr-login@v2

      - name: Build and push indexer
        working-directory: backend
        run: |
          IMAGE=${{ secrets.ECR_REGISTRY }}/defi-analytics/indexer
          docker build -f indexer/Dockerfile -t $IMAGE:${{ github.sha }} -t $IMAGE:latest .
          docker push $IMAGE:${{ github.sha }}
          docker push $IMAGE:latest

      - name: Build and push aggregator
        working-directory: backend
        run: |
          IMAGE=${{ secrets.ECR_REGISTRY }}/defi-analytics/aggregator
          docker build -f aggregator/Dockerfile -t $IMAGE:${{ github.sha }} -t $IMAGE:latest .
          docker push $IMAGE:${{ github.sha }}
          docker push $IMAGE:latest

      - name: Build and push tracker
        working-directory: backend
        run: |
          IMAGE=${{ secrets.ECR_REGISTRY }}/defi-analytics/tracker
          docker build -f tracker/Dockerfile -t $IMAGE:${{ github.sha }} -t $IMAGE:latest .
          docker push $IMAGE:${{ github.sha }}
          docker push $IMAGE:latest

  deploy:
    name: Deploy to ECS
    runs-on: ubuntu-latest
    needs: build-push
    if: github.ref == 'refs/heads/main' && github.event_name == 'push'

    steps:
      - name: Configure AWS credentials
        uses: aws-actions/configure-aws-credentials@v4
        with:
          aws-access-key-id:     ${{ secrets.AWS_ACCESS_KEY_ID }}
          aws-secret-access-key: ${{ secrets.AWS_SECRET_ACCESS_KEY }}
          aws-region:            ${{ secrets.AWS_REGION }}

      - name: Deploy indexer
        run: |
          aws ecs update-service \
            --cluster defi-analytics \
            --service indexer \
            --force-new-deployment

      - name: Deploy aggregator
        run: |
          aws ecs update-service \
            --cluster defi-analytics \
            --service aggregator \
            --force-new-deployment

      - name: Deploy tracker
        run: |
          aws ecs update-service \
            --cluster defi-analytics \
            --service tracker \
            --force-new-deployment

      - name: Wait for deployments to stabilize
        run: |
          aws ecs wait services-stable \
            --cluster defi-analytics \
            --services indexer aggregator tracker
```

---

## File: `.github/workflows/frontend.yml`

```yaml
name: Frontend CI/CD

on:
  push:
    paths:
      - 'frontend/**'
  pull_request:
    paths:
      - 'frontend/**'

jobs:
  test:
    name: Test & Build
    runs-on: ubuntu-latest

    steps:
      - uses: actions/checkout@v4

      - uses: actions/setup-node@v4
        with:
          node-version: '20'
          cache: 'npm'
          cache-dependency-path: frontend/package-lock.json

      - name: Install dependencies
        working-directory: frontend
        run: npm ci

      - name: Type check
        working-directory: frontend
        run: npx tsc --noEmit

      - name: Build
        working-directory: frontend
        env:
          VITE_AGGREGATOR_URL: http://localhost:8080
          VITE_TRACKER_URL: http://localhost:8081
        run: npm run build

  deploy:
    name: Deploy to S3 + CloudFront
    runs-on: ubuntu-latest
    needs: test
    if: github.ref == 'refs/heads/main' && github.event_name == 'push'

    steps:
      - uses: actions/checkout@v4

      - uses: actions/setup-node@v4
        with:
          node-version: '20'
          cache: 'npm'
          cache-dependency-path: frontend/package-lock.json

      - name: Install dependencies
        working-directory: frontend
        run: npm ci

      - name: Build
        working-directory: frontend
        env:
          VITE_AGGREGATOR_URL: ${{ vars.AGGREGATOR_URL }}
          VITE_TRACKER_URL: ${{ vars.TRACKER_URL }}
        run: npm run build

      - name: Configure AWS credentials
        uses: aws-actions/configure-aws-credentials@v4
        with:
          aws-access-key-id:     ${{ secrets.AWS_ACCESS_KEY_ID }}
          aws-secret-access-key: ${{ secrets.AWS_SECRET_ACCESS_KEY }}
          aws-region:            ${{ secrets.AWS_REGION }}

      - name: Sync to S3
        run: |
          aws s3 sync frontend/dist/ s3://${{ vars.FRONTEND_BUCKET }} \
            --delete \
            --cache-control "public, max-age=31536000, immutable" \
            --exclude "index.html"

          # index.html: no-cache so React Router always serves latest
          aws s3 cp frontend/dist/index.html s3://${{ vars.FRONTEND_BUCKET }}/index.html \
            --cache-control "no-cache, no-store, must-revalidate"

      - name: Invalidate CloudFront
        run: |
          aws cloudfront create-invalidation \
            --distribution-id ${{ vars.CLOUDFRONT_ID }} \
            --paths "/*"
```

---

## File: `.github/workflows/infra.yml`

```yaml
name: Infrastructure CI/CD

on:
  push:
    paths:
      - 'infra/**'
  pull_request:
    paths:
      - 'infra/**'

env:
  TF_VERSION: '1.7.5'
  WORKING_DIR: infra/environments/prod

jobs:
  validate:
    name: Validate Terraform
    runs-on: ubuntu-latest

    steps:
      - uses: actions/checkout@v4

      - uses: hashicorp/setup-terraform@v3
        with:
          terraform_version: ${{ env.TF_VERSION }}

      - name: Terraform Format Check
        working-directory: ${{ env.WORKING_DIR }}
        run: terraform fmt -check -recursive ../../

      - name: Terraform Init (no backend)
        working-directory: ${{ env.WORKING_DIR }}
        run: terraform init -backend=false

      - name: Terraform Validate
        working-directory: ${{ env.WORKING_DIR }}
        run: terraform validate

  plan:
    name: Terraform Plan
    runs-on: ubuntu-latest
    needs: validate
    if: github.event_name == 'pull_request'

    steps:
      - uses: actions/checkout@v4

      - uses: hashicorp/setup-terraform@v3
        with:
          terraform_version: ${{ env.TF_VERSION }}

      - name: Configure AWS credentials
        uses: aws-actions/configure-aws-credentials@v4
        with:
          aws-access-key-id:     ${{ secrets.AWS_ACCESS_KEY_ID }}
          aws-secret-access-key: ${{ secrets.AWS_SECRET_ACCESS_KEY }}
          aws-region:            ${{ secrets.AWS_REGION }}

      - name: Terraform Init
        working-directory: ${{ env.WORKING_DIR }}
        run: terraform init

      - name: Terraform Plan
        id: plan
        working-directory: ${{ env.WORKING_DIR }}
        run: terraform plan -no-color -var="db_password=${{ secrets.DB_PASSWORD }}" 2>&1 | tee plan.txt

      - name: Comment Plan on PR
        uses: actions/github-script@v7
        with:
          script: |
            const fs = require('fs')
            const plan = fs.readFileSync('${{ env.WORKING_DIR }}/plan.txt', 'utf8')
            const output = `#### Terraform Plan 📋
            <details><summary>Show Plan</summary>

            \`\`\`terraform
            ${plan}
            \`\`\`

            </details>`

            github.rest.issues.createComment({
              issue_number: context.issue.number,
              owner: context.repo.owner,
              repo: context.repo.repo,
              body: output
            })

  apply:
    name: Terraform Apply
    runs-on: ubuntu-latest
    needs: validate
    if: github.ref == 'refs/heads/main' && github.event_name == 'push'

    steps:
      - uses: actions/checkout@v4

      - uses: hashicorp/setup-terraform@v3
        with:
          terraform_version: ${{ env.TF_VERSION }}

      - name: Configure AWS credentials
        uses: aws-actions/configure-aws-credentials@v4
        with:
          aws-access-key-id:     ${{ secrets.AWS_ACCESS_KEY_ID }}
          aws-secret-access-key: ${{ secrets.AWS_SECRET_ACCESS_KEY }}
          aws-region:            ${{ secrets.AWS_REGION }}

      - name: Terraform Init
        working-directory: ${{ env.WORKING_DIR }}
        run: terraform init

      - name: Terraform Apply
        working-directory: ${{ env.WORKING_DIR }}
        run: terraform apply -auto-approve -var="db_password=${{ secrets.DB_PASSWORD }}"
```

---

## Acceptance Criteria

- [ ] `backend.yml` triggers only when files under `backend/` change
- [ ] `frontend.yml` triggers only when files under `frontend/` change
- [ ] `infra.yml` triggers only when files under `infra/` change
- [ ] Matrix test covers Go 1.22 and 1.23
- [ ] Build+push+deploy jobs only run on push to main (not on PRs)
- [ ] Terraform plan output is posted as PR comment
- [ ] S3 sync uses separate cache headers for index.html vs hashed assets
- [ ] `aws ecs wait services-stable` ensures deployment health before pipeline succeeds
- [ ] No secrets hardcoded in workflow YAML — all from `secrets.*` or `vars.*`
