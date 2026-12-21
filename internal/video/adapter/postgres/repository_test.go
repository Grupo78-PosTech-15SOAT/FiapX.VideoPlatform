package postgres

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/testinfra"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/domain"
	"github.com/Grupo78-PosTech-15SOAT/FiapX.VideoPlatform/internal/video/usecase"
)

// Teste de integração: PostgreSQL real com o schema de db/init.
func TestRepositoryIntegration(t *testing.T) {
	db := testinfra.Postgres(t, "video_db", "video_user", "video_pass")
	repo := NewRepository(db)
	ctx := context.Background()
	userID := uuid.NewString()
	base := time.Now().UTC().Truncate(time.Microsecond)

	newVideo := func(name string, createdAt time.Time) domain.Video {
		id := uuid.NewString()
		return domain.Video{
			ID: id, UserID: userID, OriginalFilename: name, StorageKey: "videos/" + id + ".mp4",
			SizeBytes: 123, Status: domain.StatusPending, CreatedAt: createdAt, UpdatedAt: createdAt,
		}
	}
	evt := func(id string) usecase.OutboxEvent {
		return usecase.OutboxEvent{RoutingKey: "video.uploaded", Payload: []byte(fmt.Sprintf(`{"video_id":%q}`, id))}
	}
	pendingOutbox := func(t *testing.T) int {
		t.Helper()
		var n int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM outbox WHERE published_at IS NULL`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	first := newVideo("primeiro.mp4", base)
	second := newVideo("segundo.mp4", base.Add(time.Second))

	t.Run("grava vídeo e evento de outbox na mesma transação", func(t *testing.T) {
		for _, v := range []domain.Video{first, second} {
			if err := repo.CreateWithOutbox(ctx, v, evt(v.ID)); err != nil {
				t.Fatal(err)
			}
		}
		if n := pendingOutbox(t); n != 2 {
			t.Fatalf("esperava 2 eventos pendentes, veio %d", n)
		}
	})

	t.Run("transação é desfeita se o evento falhar", func(t *testing.T) {
		v := newVideo("invalido.mp4", base)
		bad := usecase.OutboxEvent{RoutingKey: "video.uploaded", Payload: []byte("não é json")}
		if err := repo.CreateWithOutbox(ctx, v, bad); err == nil {
			t.Fatal("esperava erro com payload inválido")
		}
		if _, err := repo.FindByID(ctx, v.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("vídeo não deveria existir após rollback, veio %v", err)
		}
	})

	t.Run("busca e lista do mais recente para o mais antigo", func(t *testing.T) {
		got, err := repo.FindByID(ctx, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.OriginalFilename != first.OriginalFilename || got.Status != domain.StatusPending || got.SizeBytes != 123 {
			t.Fatalf("vídeo divergente: %+v", got)
		}
		list, err := repo.ListByUser(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 2 || list[0].ID != second.ID || list[1].ID != first.ID {
			t.Fatalf("ordem inesperada: %+v", list)
		}
		if other, _ := repo.ListByUser(ctx, uuid.NewString()); len(other) != 0 {
			t.Fatal("outro usuário não deveria ver estes vídeos")
		}
		for _, id := range []string{uuid.NewString(), "nao-e-uuid", "download", ""} {
			if _, err := repo.FindByID(ctx, id); !errors.Is(err, domain.ErrNotFound) {
				t.Fatalf("id %q: esperava ErrNotFound, veio %v", id, err)
			}
		}
	})

	t.Run("máquina de estados não regride status final", func(t *testing.T) {
		apply := func(u usecase.StatusUpdate) bool {
			t.Helper()
			ok, err := repo.ApplyStatus(ctx, u)
			if err != nil {
				t.Fatal(err)
			}
			return ok
		}
		if !apply(usecase.StatusUpdate{VideoID: first.ID, Status: domain.StatusProcessing, OccurredAt: base.Add(time.Minute)}) {
			t.Fatal("PENDING -> PROCESSING deveria ser aplicado")
		}
		if !apply(usecase.StatusUpdate{VideoID: first.ID, Status: domain.StatusDone, FrameCount: 42, ZipKey: "zips/x.zip", OccurredAt: base.Add(2 * time.Minute)}) {
			t.Fatal("PROCESSING -> DONE deveria ser aplicado")
		}
		if apply(usecase.StatusUpdate{VideoID: first.ID, Status: domain.StatusProcessing, OccurredAt: base.Add(3 * time.Minute)}) {
			t.Fatal("evento atrasado não deveria regredir DONE")
		}
		got, _ := repo.FindByID(ctx, first.ID)
		if got.Status != domain.StatusDone || got.FrameCount != 42 || got.ZipKey != "zips/x.zip" || got.ErrorMessage != "" {
			t.Fatalf("estado final inesperado: %+v", got)
		}

		apply(usecase.StatusUpdate{VideoID: second.ID, Status: domain.StatusFailed, ErrorMessage: "vídeo inválido", OccurredAt: base})
		got, _ = repo.FindByID(ctx, second.ID)
		if got.Status != domain.StatusFailed || got.ErrorMessage != "vídeo inválido" {
			t.Fatalf("falha não registrada: %+v", got)
		}
	})

	t.Run("relay publica pendentes e marca como enviados", func(t *testing.T) {
		var published []string
		n, err := repo.RelayPending(ctx, 10, func(_ context.Context, rk string, payload []byte) error {
			published = append(published, rk+" "+string(payload))
			return nil
		})
		if err != nil || n != 2 || len(published) != 2 {
			t.Fatalf("esperava 2 publicações: n=%d err=%v %v", n, err, published)
		}
		if pendingOutbox(t) != 0 {
			t.Fatal("eventos deveriam estar marcados como publicados")
		}
		n, _ = repo.RelayPending(ctx, 10, func(context.Context, string, []byte) error { return nil })
		if n != 0 {
			t.Fatal("eventos já publicados não podem ser reenviados")
		}
	})

	t.Run("falha na publicação mantém o evento pendente", func(t *testing.T) {
		v := newVideo("broker-fora.mp4", base)
		if err := repo.CreateWithOutbox(ctx, v, evt(v.ID)); err != nil {
			t.Fatal(err)
		}
		n, err := repo.RelayPending(ctx, 10, func(context.Context, string, []byte) error { return errors.New("broker fora") })
		if err == nil || n != 0 || pendingOutbox(t) != 1 {
			t.Fatalf("evento deveria continuar pendente: n=%d err=%v", n, err)
		}
		_, _ = repo.RelayPending(ctx, 10, func(context.Context, string, []byte) error { return nil })
	})

	t.Run("relays concorrentes não duplicam eventos (SKIP LOCKED)", func(t *testing.T) {
		const total = 30
		for i := range total {
			v := newVideo(fmt.Sprintf("conc%d.mp4", i), base)
			if err := repo.CreateWithOutbox(ctx, v, evt(v.ID)); err != nil {
				t.Fatal(err)
			}
		}
		var mu sync.Mutex
		seen := map[string]int{}
		publish := func(_ context.Context, _ string, payload []byte) error {
			time.Sleep(5 * time.Millisecond) // segura o lock para forçar disputa entre réplicas
			mu.Lock()
			seen[string(payload)]++
			mu.Unlock()
			return nil
		}
		var wg sync.WaitGroup
		for range 4 { // simula 4 réplicas do video-service
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					n, err := repo.RelayPending(ctx, 5, publish)
					if err != nil {
						t.Error(err)
						return
					}
					if n == 0 {
						return
					}
				}
			}()
		}
		wg.Wait()
		// Uma réplica pode ter saído ao ver só linhas travadas pelas outras: drena o que restou.
		for {
			if n, _ := repo.RelayPending(ctx, total, publish); n == 0 {
				break
			}
		}
		if pendingOutbox(t) != 0 {
			t.Fatal("todos os eventos deveriam estar publicados")
		}
		if len(seen) != total {
			t.Fatalf("esperava %d eventos distintos, veio %d", total, len(seen))
		}
		for payload, count := range seen {
			if count != 1 {
				t.Fatalf("evento publicado %d vezes: %s", count, payload)
			}
		}
	})
}
