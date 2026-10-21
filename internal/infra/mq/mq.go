// Package mq 封装 Kafka 的生产与消费。
//
// 只看两件事：生产者怎么保证"不丢"，消费者怎么保证"重复消费不出错"。
// 前者靠 acks=all，后者靠下游幂等（事件表主键）——这两条是 Kafka 用起来的核心。
package mq

import (
	domainevent "adx-lite/internal/domain/event"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/segmentio/kafka-go"
)

// Publisher 是"发事件"的端口。
//
// service 层依赖这个接口而不是 *Kafka：测试里可以换成记录型假实现，
// 也顺便表达了"业务不关心事件发到哪儿去"。
type Publisher interface {
	Publish(ctx context.Context, event domainevent.Event) error
}

// Kafka 是 Publisher 的 Kafka 实现。
type Kafka struct {
	writer *kafka.Writer
	topic  string
}

// NewKafka 创建生产者。
func NewKafka(brokers []string, topic string) *Kafka {
	writer := &kafka.Writer{
		Addr:  kafka.TCP(brokers...),
		Topic: topic,
		// Hash 分区：同一个广告的事件落在同一分区，保证顺序（计费依赖顺序）。
		Balancer: &kafka.Hash{},
		// 不丢消息的关键：等所有副本确认。代价是延迟略高，广告事件可以接受。
		RequiredAcks: kafka.RequireAll,
		BatchSize:    100,
		BatchTimeout: 100 * time.Millisecond,
		WriteTimeout: 5 * time.Second,
		Async:        false,
	}
	return &Kafka{writer: writer, topic: topic}
}

// Publish 投递一条事件。
func (k *Kafka) Publish(ctx context.Context, event domainevent.Event) error {
	if k == nil || k.writer == nil {
		return errors.New("kafka producer 未初始化")
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	return k.writer.WriteMessages(ctx, kafka.Message{
		Key:   []byte(fmt.Sprintf("%d", event.AdID)),
		Value: payload,
		Time:  event.OccurredAt,
	})
}

// Close 关闭生产者（会 flush 缓冲区）。
func (k *Kafka) Close() error {
	if k == nil || k.writer == nil {
		return nil
	}
	return k.writer.Close()
}

// Handler 处理一条事件。
type Handler func(ctx context.Context, event domainevent.Event) error

// Consumer 是 Kafka 消费者。
type Consumer struct {
	reader *kafka.Reader
}

// NewConsumer 创建消费者。
func NewConsumer(brokers []string, topic string, groupID string) *Consumer {
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:  brokers,
		Topic:    topic,
		GroupID:  groupID,
		MinBytes: 1,
		MaxBytes: 10 << 20, // 10MB
		MaxWait:  500 * time.Millisecond,
		// 手动提交：处理成功后才提交 offset，避免"提交了但没落库"的丢数据。
		CommitInterval: 0,
		StartOffset:    kafka.FirstOffset,
	})
	return &Consumer{reader: reader}
}

// Run 阻塞消费，直到 ctx 取消。
//
// 处理失败的处理策略：
//   - 重试一次（应对瞬时故障，例如数据库抖动）；
//   - 仍失败则记录并提交 offset —— 宁可丢一条事件，也不要用一条坏消息堵住整个分区。
//     真实系统应该把它写进死信队列，这里为了保持代码短，用日志代替。
func (c *Consumer) Run(ctx context.Context, handler Handler) error {
	defer c.reader.Close()
	for {
		message, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil
			}
			return err
		}

		var event domainevent.Event
		if err := json.Unmarshal(message.Value, &event); err != nil {
			log.Printf("[mq] 无法解析消息（partition=%d offset=%d）: %v", message.Partition, message.Offset, err)
			_ = c.reader.CommitMessages(ctx, message)
			continue
		}

		if err := handleWithRetry(ctx, handler, event); err != nil {
			log.Printf("[mq] 处理事件失败，跳过 ad=%d type=%s: %v", event.AdID, event.Type, err)
		}
		if err := c.reader.CommitMessages(ctx, message); err != nil {
			log.Printf("[mq] 提交 offset 失败: %v", err)
		}
	}
}

func handleWithRetry(ctx context.Context, handler Handler, event domainevent.Event) error {
	err := handler(ctx, event)
	if err == nil {
		return nil
	}
	time.Sleep(50 * time.Millisecond)
	return handler(ctx, event)
}
